package infra

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/huncoding/payment-processor-course/pkg/memcache"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestStaticGeoResolverCountryCode(t *testing.T) {
	resolver := NewStaticGeoResolver()

	tests := []struct {
		ip      string
		want    string
		wantErr bool
	}{
		{ip: "127.0.0.1", want: "BR"},
		{ip: "::1", want: "BR"},
		{ip: "203.0.113.1", want: "BR"},
		{ip: " 127.0.0.1 ", want: "BR"},
		{ip: "192.0.2.1", want: "US"},
		{ip: "203.0.113.10", want: "US"},
		{ip: "198.51.100.1", want: "GB"},
		{ip: "198.51.100.77", want: "GB"},
		{ip: "198.51.100.88", want: "GB"},
		{ip: "172.18.0.1", want: "ZZ"},
		{ip: "192.168.1.20", want: "ZZ"},
		{ip: "8.8.8.8", wantErr: true},
		{ip: "", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.ip, func(t *testing.T) {
			got, err := resolver.CountryCode(context.Background(), tt.ip)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("CountryCode(%q) error = nil, want error", tt.ip)
				}
				return
			}
			if err != nil {
				t.Fatalf("CountryCode(%q) error = %v", tt.ip, err)
			}
			if got != tt.want {
				t.Errorf("CountryCode(%q) = %q, want %q", tt.ip, got, tt.want)
			}
		})
	}
}

func TestNewHTTPGeoResolver(t *testing.T) {
	r := NewHTTPGeoResolver()
	t.Cleanup(func() {
		_ = r.cache.Close()
	})
	if r.client == nil || r.cache == nil {
		t.Fatalf("NewHTTPGeoResolver() = %#v, want initialized client and cache", r)
	}
}

func TestHTTPGeoResolverCountryCode(t *testing.T) {
	newResolver := func(fn roundTripFunc) *HTTPGeoResolver {
		cache := memcache.New[string](time.Minute, time.Minute)
		t.Cleanup(func() {
			_ = cache.Close()
		})
		return &HTTPGeoResolver{
			client: &http.Client{Transport: fn},
			cache:  cache,
		}
	}

	t.Run("does not send private IPs to external geo API", func(t *testing.T) {
		r := newResolver(func(req *http.Request) (*http.Response, error) {
			t.Fatalf("unexpected external request for private IP: %s", req.URL)
			return nil, errors.New("unexpected request")
		})
		got, err := r.CountryCode(context.Background(), "172.18.0.1")
		if err != nil || got != "ZZ" {
			t.Fatalf("CountryCode(private IP) = %q, %v, want ZZ, nil", got, err)
		}
	})

	t.Run("fetches and caches country code", func(t *testing.T) {
		calls := 0
		r := newResolver(func(req *http.Request) (*http.Response, error) {
			calls++
			if req.URL.String() != "https://ipapi.co/1.2.3.4/json/" {
				t.Fatalf("unexpected request URL %q", req.URL.String())
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"country_code":"US"}`)),
				Header:     make(http.Header),
				Request:    req,
			}, nil
		})

		got, err := r.CountryCode(context.Background(), "1.2.3.4")
		if err != nil || got != "US" {
			t.Fatalf("first CountryCode() = (%q, %v), want (US, nil)", got, err)
		}
		callsAfterFirst := calls
		if callsAfterFirst != 1 {
			t.Fatalf("first lookup made %d HTTP calls, want 1", callsAfterFirst)
		}

		got, err = r.CountryCode(context.Background(), "1.2.3.4")
		if err != nil || got != "US" {
			t.Fatalf("cached CountryCode() = (%q, %v), want (US, nil)", got, err)
		}
		if calls != callsAfterFirst {
			t.Fatalf("cached lookup made %d HTTP calls, want %d", calls, callsAfterFirst)
		}
	})

	t.Run("returns transport error", func(t *testing.T) {
		wantErr := errors.New("network down")
		r := newResolver(func(*http.Request) (*http.Response, error) {
			return nil, wantErr
		})

		_, err := r.CountryCode(context.Background(), "1.2.3.4")
		if !errors.Is(err, wantErr) {
			t.Fatalf("CountryCode() error = %v, want %v", err, wantErr)
		}
	})

	t.Run("returns error on non-200 status", func(t *testing.T) {
		r := newResolver(func(req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusTooManyRequests,
				Body:       io.NopCloser(strings.NewReader(`{}`)),
				Header:     make(http.Header),
				Request:    req,
			}, nil
		})

		_, err := r.CountryCode(context.Background(), "1.2.3.4")
		if err == nil || !strings.Contains(err.Error(), "unexpected status code: 429") {
			t.Fatalf("CountryCode() error = %v, want status 429 error", err)
		}
	})

	t.Run("returns error on invalid JSON", func(t *testing.T) {
		r := newResolver(func(req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader("not-json")),
				Header:     make(http.Header),
				Request:    req,
			}, nil
		})

		_, err := r.CountryCode(context.Background(), "1.2.3.4")
		if err == nil || !strings.Contains(err.Error(), "failed to decode response") {
			t.Fatalf("CountryCode() error = %v, want decode error", err)
		}
	})
}
