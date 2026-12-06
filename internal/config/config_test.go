package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func writeFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), fileName)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoad(t *testing.T) {
	noFile := filepath.Join(t.TempDir(), "missing.json")
	fullFile := writeFile(t, `{"client_id":"file-id","client_secret":"file-secret"}`)
	idOnlyFile := writeFile(t, `{"client_id":"file-id"}`)

	tests := []struct {
		name    string
		env     map[string]string
		path    string
		want    Config
		wantErr string
	}{
		{
			name: "env only",
			env:  map[string]string{EnvClientID: "env-id", EnvClientSecret: "env-secret"},
			path: noFile,
			want: Config{ClientID: "env-id", ClientSecret: "env-secret"},
		},
		{
			name: "file only",
			path: fullFile,
			want: Config{ClientID: "file-id", ClientSecret: "file-secret"},
		},
		{
			name: "env wins over file",
			env:  map[string]string{EnvClientID: "env-id"},
			path: fullFile,
			want: Config{ClientID: "env-id", ClientSecret: "file-secret"},
		},
		{
			name: "file and env combine",
			env:  map[string]string{EnvClientSecret: "env-secret"},
			path: idOnlyFile,
			want: Config{ClientID: "file-id", ClientSecret: "env-secret"},
		},
		{
			name:    "missing client id names it",
			env:     map[string]string{EnvClientSecret: "env-secret"},
			path:    noFile,
			wantErr: EnvClientID,
		},
		{
			name:    "missing client secret names it",
			path:    idOnlyFile,
			wantErr: EnvClientSecret,
		},
		{
			name:    "malformed file",
			path:    writeFile(t, `{not json`),
			wantErr: "parse config file",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := load(env(tt.env), tt.path)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want it to contain %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestErrorDoesNotLeakSecret(t *testing.T) {
	_, err := load(env(map[string]string{EnvClientSecret: "super-secret"}), filepath.Join(t.TempDir(), "x.json"))
	if err == nil {
		t.Fatal("want an error for the missing client id")
	}
	if strings.Contains(err.Error(), "super-secret") {
		t.Errorf("error leaks the secret: %v", err)
	}
}

func TestPath(t *testing.T) {
	path, err := Path()
	if err != nil {
		t.Skipf("no user config dir here: %v", err)
	}
	if want := filepath.Join(appDir, fileName); !strings.HasSuffix(path, want) {
		t.Errorf("Path() = %q, want it to end in %q", path, want)
	}
}
