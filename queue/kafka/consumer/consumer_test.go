package consumer

import (
	"errors"
	"testing"

	"github.com/baby-hero-404/gocore/stderr"
)

func TestNewConsumer_Validation(t *testing.T) {
	tests := []struct {
		name        string
		cfg         Config
		expectError bool
	}{
		{
			name: "missing brokers",
			cfg: Config{
				Topic:   "test-topic",
				GroupID: "test-group",
			},
			expectError: true,
		},
		{
			name: "missing topic",
			cfg: Config{
				Brokers: []string{"localhost:9092"},
				GroupID: "test-group",
			},
			expectError: true,
		},
		{
			name: "missing group_id",
			cfg: Config{
				Brokers: []string{"localhost:9092"},
				Topic:   "test-topic",
			},
			expectError: true,
		},
		{
			name: "min_bytes above max_bytes",
			cfg: Config{
				Brokers:  []string{"localhost:9092"},
				Topic:    "test-topic",
				GroupID:  "test-group",
				MinBytes: 10e3,
				MaxBytes: 1e3,
			},
			expectError: true,
		},
		{
			name: "unknown start_offset",
			cfg: Config{
				Brokers:     []string{"localhost:9092"},
				Topic:       "test-topic",
				GroupID:     "test-group",
				StartOffset: 42,
			},
			expectError: true,
		},
		{
			name: "only max_bytes lowered",
			cfg: Config{
				Brokers:  []string{"localhost:9092"},
				Topic:    "test-topic",
				GroupID:  "test-group",
				MaxBytes: 1e3,
			},
			expectError: false,
		},
		{
			name: "valid config",
			cfg: Config{
				Brokers: []string{"localhost:9092"},
				Topic:   "test-topic",
				GroupID: "test-group",
			},
			expectError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := New(tt.cfg)
			if tt.expectError {
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
				var stdErr *stderr.Error
				if !errors.As(err, &stdErr) {
					t.Fatalf("expected stderr.Error, got %T", err)
				}
				if stdErr.Code != stderr.CodeValidationFailed {
					t.Errorf("expected CodeValidationFailed, got %v", stdErr.Code)
				}
			} else {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if c == nil {
					t.Fatal("expected consumer instance, got nil")
				}
			}
		})
	}
}
