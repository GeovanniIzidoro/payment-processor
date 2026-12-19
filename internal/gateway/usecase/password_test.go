package usecase

import "testing"

func TestPasswordHashVerification(t *testing.T) {
	hash, err := hashPassword("correct-horse-battery")
	if err != nil {
		t.Fatalf("hashPassword() error = %v", err)
	}

	tests := []struct {
		name     string
		encoded  string
		password string
		want     bool
	}{
		{name: "correct password", encoded: hash, password: "correct-horse-battery", want: true},
		{name: "wrong password", encoded: hash, password: "different-password", want: false},
		{name: "malformed hash", encoded: "invalid", password: "correct-horse-battery", want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := verifyPassword(test.encoded, test.password)
			if err != nil {
				t.Fatalf("verifyPassword() error = %v", err)
			}
			if got != test.want {
				t.Fatalf("verifyPassword() = %t, want %t", got, test.want)
			}
		})
	}
}
