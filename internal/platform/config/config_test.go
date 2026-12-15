package config

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestString(t *testing.T) {
	tests := []struct {
		name  string
		value string
		def   string
		want  string
	}{
		{name: "uses environment value", value: "configured", def: "default", want: "configured"},
		{name: "uses default for empty value", value: "", def: "default", want: "default"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("CONFIG_TEST_STRING", tt.value)
			if got := String("CONFIG_TEST_STRING", tt.def); got != tt.want {
				t.Errorf("String() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestInt(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  int
	}{
		{name: "valid integer", value: "42", want: 42},
		{name: "invalid integer", value: "not-an-int", want: 0},
		{name: "empty value", value: "", want: 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("CONFIG_TEST_INT", tt.value)
			if got := Int("CONFIG_TEST_INT"); got != tt.want {
				t.Errorf("Int() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestDuration(t *testing.T) {
	defaultDuration := 3 * time.Second
	tests := []struct {
		name  string
		value string
		want  time.Duration
	}{
		{name: "valid duration", value: "250ms", want: 250 * time.Millisecond},
		{name: "invalid duration", value: "soon", want: defaultDuration},
		{name: "empty value", value: "", want: defaultDuration},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("CONFIG_TEST_DURATION", tt.value)
			if got := Duration("CONFIG_TEST_DURATION", defaultDuration); got != tt.want {
				t.Errorf("Duration() = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestMustString(t *testing.T) {
	t.Run("returns configured value", func(t *testing.T) {
		t.Setenv("CONFIG_TEST_REQUIRED", "configured")
		if got := MustString("CONFIG_TEST_REQUIRED"); got != "configured" {
			t.Errorf("MustString() = %q, want configured", got)
		}
	})

	t.Run("exits when value is missing", func(t *testing.T) {
		if os.Getenv("CONFIG_TEST_MUST_STRING_CHILD") == "1" {
			t.Setenv("CONFIG_TEST_REQUIRED", "")
			MustString("CONFIG_TEST_REQUIRED")
			return
		}

		cmd := exec.Command(os.Args[0], "-test.run=^TestMustString$")
		cmd.Env = append(os.Environ(), "CONFIG_TEST_MUST_STRING_CHILD=1", "CONFIG_TEST_REQUIRED=")
		output, err := cmd.CombinedOutput()
		if exitErr, ok := err.(*exec.ExitError); !ok || exitErr.ExitCode() != 1 {
			t.Fatalf("child exit = %v, output = %q, want exit code 1", err, output)
		}
		if !strings.Contains(string(output), "Missing required config: CONFIG_TEST_REQUIRED") {
			t.Fatalf("child output = %q, want missing-config message", output)
		}
	})
}
