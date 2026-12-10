package main

import (
	"errors"
	"testing"
)

func TestLoadConfig(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		env     map[string]string
		want    config
		wantErr error
	}{
		{
			name: "defaults the http address",
			env:  map[string]string{"DATABASE_URL": "postgres://db"},
			want: config{databaseURL: "postgres://db", httpAddr: ":8080"},
		},
		{
			name: "reads every variable",
			env:  map[string]string{"DATABASE_URL": "postgres://db", "HTTP_ADDR": "127.0.0.1:9000"},
			want: config{databaseURL: "postgres://db", httpAddr: "127.0.0.1:9000"},
		},
		{
			name:    "requires the database url",
			env:     map[string]string{"HTTP_ADDR": ":9000"},
			wantErr: errMissingDatabaseURL,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := loadConfig(func(key string) string { return tt.env[key] })
			if !errors.Is(err, tt.wantErr) || got != tt.want {
				t.Errorf("loadConfig() = %+v, %v; want %+v, %v", got, err, tt.want, tt.wantErr)
			}
		})
	}
}
