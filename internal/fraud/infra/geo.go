package infra

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/huncoding/payment-processor-course/pkg/memcache"
)

// GeoResolver resolves a client IP to an ISO 3166 alpha-2 country code.
type GeoResolver interface {
	CountryCode(ctx context.Context, ip string) (string, error)
}

// StaticGeoResolver answers from a fixed table. It is the default offline
// resolver and is also used by the local demo.
type StaticGeoResolver struct{}

func NewStaticGeoResolver() *StaticGeoResolver {
	return &StaticGeoResolver{}
}

func (StaticGeoResolver) CountryCode(_ context.Context, ip string) (string, error) {
	value := strings.TrimSpace(ip)
	switch value {
	case "127.0.0.1", "::1", "203.0.113.1":
		return "BR", nil
	case "192.0.2.1", "203.0.113.10":
		return "US", nil
	case "198.51.100.1", "198.51.100.77", "198.51.100.88":
		return "GB", nil
	default:
		parsed := net.ParseIP(value)
		if parsed == nil {
			return "", fmt.Errorf("invalid IP address %q", ip)
		}
		// Local/container IPs have no meaningful public geolocation. Return the
		// ISO user-assigned unknown code so investigation can continue without
		// treating an unavailable location as a tool failure.
		if parsed.IsPrivate() || parsed.IsLoopback() || parsed.IsLinkLocalUnicast() || parsed.IsLinkLocalMulticast() {
			return "ZZ", nil
		}
		return "", fmt.Errorf("no static country code for public IP %q", ip)
	}
}

// HTTPGeoResolver calls ipapi.co with an in-process cache in front, since the
// free tier is heavily rate-limited and the same IPs recur constantly.
type HTTPGeoResolver struct {
	client *http.Client
	cache  *memcache.Cache[string]
}

func NewHTTPGeoResolver() *HTTPGeoResolver {
	return &HTTPGeoResolver{
		client: &http.Client{Timeout: 3 * time.Second},
		cache:  memcache.New[string](6*time.Hour, time.Hour),
	}
}

func isNonPublicIP(ip string) bool {
	parsed := net.ParseIP(strings.TrimSpace(ip))
	return parsed != nil && (parsed.IsPrivate() || parsed.IsLoopback() || parsed.IsLinkLocalUnicast() || parsed.IsLinkLocalMulticast())
}

// CountryCode resolves documentation ranges to fixed countries
// so demos can trigger the impossible travel deterministically.
func (r *HTTPGeoResolver) CountryCode(_ context.Context, ip string) (string, error) {
	if isNonPublicIP(ip) {
		return "ZZ", nil
	}
	if net.ParseIP(strings.TrimSpace(ip)) == nil {
		return "", fmt.Errorf("invalid IP address %q", ip)
	}
	if code, ok := r.cache.Get(ip); ok {
		return code, nil
	}

	url := fmt.Sprintf("https://ipapi.co/%s/json/", ip)
	response, err := r.client.Get(url)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("geo: unexpected status code: %d", response.StatusCode)
	}

	var body struct {
		CountryCode string `json:"country_code"`
	}

	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		return "", fmt.Errorf("geo: failed to decode response: %w", err)
	}

	r.cache.Set(ip, body.CountryCode)
	return body.CountryCode, nil
}
