package docker

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func containsArgument(arguments []string, want string) bool {
	for _, argument := range arguments {
		if argument == want {
			return true
		}
	}
	return false
}

func stubLoginCommand(t *testing.T, run func(cmd *exec.Cmd) ([]byte, error)) {
	t.Helper()
	original := runLoginCommand
	t.Cleanup(func() { runLoginCommand = original })
	runLoginCommand = run
}

func TestCommandLoginPasswordStdinKeepsTokenOutOfArgs(t *testing.T) {
	cmd := commandLoginPasswordStdin(
		Login{Registry: "jfrog.example.com", Username: "oidc-user"},
		"secret-access-token",
	)

	arguments := strings.Join(cmd.Args, " ")
	if strings.Contains(arguments, "secret-access-token") {
		t.Fatalf("command arguments expose access token: %q", arguments)
	}
	if containsArgument(cmd.Args, "-p") || !containsArgument(cmd.Args, "--password-stdin") {
		t.Fatalf("command arguments do not use password stdin: %q", arguments)
	}
	if got := cmd.Args[len(cmd.Args)-1]; got != "jfrog.example.com" {
		t.Fatalf("login registry = %q", got)
	}
	stdin, err := io.ReadAll(cmd.Stdin)
	if err != nil {
		t.Fatal(err)
	}
	if string(stdin) != "secret-access-token" {
		t.Fatalf("stdin = %q", stdin)
	}
}

func TestAuthenticateArtifactoryOIDCSkipsSameOriginBaseLogin(t *testing.T) {
	dockerConfig := secureDockerConfig(t)

	var commands []*exec.Cmd
	stubLoginCommand(t, func(cmd *exec.Cmd) ([]byte, error) {
		commands = append(commands, cmd)
		if err := os.WriteFile(filepath.Join(dockerConfig, "config.json"), []byte(`{"auths":{}}`), 0666); err != nil {
			t.Fatal(err)
		}
		return []byte("Login Succeeded"), nil
	})

	prepared := &preparedArtifactoryOIDC{
		Registries:          []string{"jfrog.example.com"},
		Username:            "oidc-user",
		AccessToken:         "secret-access-token",
		SameOriginBaseImage: true,
	}
	plugin := Plugin{
		BaseImageRegistry: "https://jfrog.example.com/v2/",
		artifactoryOIDC:   prepared,
	}
	if err := plugin.authenticate(); err != nil {
		t.Fatalf("authenticate() error = %v", err)
	}
	if len(commands) != 1 {
		t.Fatalf("login command count = %d, want 1", len(commands))
	}
	if got := commands[0].Args[len(commands[0].Args)-1]; got != "jfrog.example.com" {
		t.Fatalf("login registry = %q", got)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(dockerConfig, "config.json"))
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != 0600 {
			t.Fatalf("config.json permissions = %04o, want 0600", got)
		}
	}
	if prepared.Username != "" || prepared.AccessToken != "" {
		t.Fatal("JFrog credentials were not cleared after login")
	}
}

func TestAuthenticateArtifactoryOIDCPreservesDifferentOriginBaseLogin(t *testing.T) {
	secureDockerConfig(t)

	var commands []*exec.Cmd
	stubLoginCommand(t, func(cmd *exec.Cmd) ([]byte, error) {
		commands = append(commands, cmd)
		return []byte("Login Succeeded"), nil
	})

	plugin := Plugin{
		BaseImageRegistry: "https://index.docker.io/v1/",
		BaseImageUsername: "base-user",
		BaseImagePassword: "base-password",
		artifactoryOIDC: &preparedArtifactoryOIDC{
			Registries:  []string{"jfrog.example.com", "jfrog.example.com:443"},
			Username:    "oidc-user",
			AccessToken: "secret-access-token",
		},
	}
	if err := plugin.authenticate(); err != nil {
		t.Fatalf("authenticate() error = %v", err)
	}
	if len(commands) != 3 {
		t.Fatalf("login command count = %d, want 3", len(commands))
	}
	if got := commands[0].Args[len(commands[0].Args)-1]; got != "https://index.docker.io/v1/" {
		t.Fatalf("base-image login registry = %q", got)
	}
	for index, want := range []string{"jfrog.example.com", "jfrog.example.com:443"} {
		cmd := commands[index+1]
		if got := cmd.Args[len(cmd.Args)-1]; got != want {
			t.Fatalf("OIDC login registry = %q, want %q", got, want)
		}
		if strings.Contains(strings.Join(cmd.Args, " "), "secret-access-token") {
			t.Fatal("OIDC login command arguments expose access token")
		}
	}
}

func TestAuthenticateArtifactoryOIDCStopsOnLoginFailure(t *testing.T) {
	secureDockerConfig(t)

	calls := 0
	stubLoginCommand(t, func(*exec.Cmd) ([]byte, error) {
		calls++
		return []byte("Error response from daemon: Get \"https://jfrog.example.com/v2/\": unauthorized: bad credentials secret-access-token\n"), errors.New("exit status 1")
	})

	plugin := Plugin{
		artifactoryOIDC: &preparedArtifactoryOIDC{
			Registries:  []string{"jfrog.example.com", "jfrog.example.com:443"},
			Username:    "oidc-user",
			AccessToken: "secret-access-token",
		},
	}
	var err error
	printed := captureStdout(t, func() { err = plugin.authenticate() })
	if err == nil {
		t.Fatal("authenticate() error = nil, want login error")
	}
	if strings.Contains(printed, "secret-access-token") {
		t.Fatalf("login output exposes token: %q", printed)
	}
	if !strings.Contains(printed, "unauthorized: bad credentials ********") {
		t.Fatalf("login output = %q, want sanitized docker error", printed)
	}
	if strings.Contains(err.Error(), "secret-access-token") {
		t.Fatalf("authenticate() error exposes token: %v", err)
	}
	if calls != 1 {
		t.Fatalf("login command count = %d, want 1", calls)
	}
}

func TestAuthenticatePreservesNonOIDCMethods(t *testing.T) {
	t.Run("username and password", func(t *testing.T) {
		var command *exec.Cmd
		stubLoginCommand(t, func(cmd *exec.Cmd) ([]byte, error) {
			command = cmd
			return []byte("Login Succeeded"), nil
		})
		plugin := Plugin{Login: Login{
			Registry: "registry.example.com",
			Username: "user",
			Password: "password",
		}}
		if err := plugin.authenticate(); err != nil {
			t.Fatalf("authenticate() error = %v", err)
		}
		if command == nil || !containsArgument(command.Args, "-p") {
			t.Fatalf("username/password login command = %#v", command)
		}
	})

	t.Run("access token", func(t *testing.T) {
		var command *exec.Cmd
		stubLoginCommand(t, func(cmd *exec.Cmd) ([]byte, error) {
			command = cmd
			return []byte("Login Succeeded"), nil
		})
		plugin := Plugin{Login: Login{
			Registry:    "registry.example.com",
			AccessToken: "access-token",
		}}
		if err := plugin.authenticate(); err != nil {
			t.Fatalf("authenticate() error = %v", err)
		}
		if command == nil || !containsArgument(command.Args, "--password-stdin") {
			t.Fatalf("access-token login command = %#v", command)
		}
	})

	t.Run("base image connector", func(t *testing.T) {
		var commands []*exec.Cmd
		stubLoginCommand(t, func(cmd *exec.Cmd) ([]byte, error) {
			commands = append(commands, cmd)
			return []byte("Login Succeeded"), nil
		})
		plugin := Plugin{
			BaseImageRegistry: "https://index.docker.io/v1/",
			BaseImageUsername: "base-user",
			BaseImagePassword: "base-password",
		}
		if err := plugin.authenticate(); err != nil {
			t.Fatalf("authenticate() error = %v", err)
		}
		if len(commands) != 1 || !containsArgument(commands[0].Args, "-p") {
			t.Fatalf("base-image login commands = %#v", commands)
		}
	})

	t.Run("guest", func(t *testing.T) {
		stubLoginCommand(t, func(*exec.Cmd) ([]byte, error) {
			t.Fatal("unexpected Docker login")
			return nil, nil
		})
		if err := (Plugin{}).authenticate(); err != nil {
			t.Fatalf("authenticate() error = %v", err)
		}
	})
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	original := os.Stdout
	os.Stdout = writer
	defer func() { os.Stdout = original }()
	fn()
	writer.Close()
	output, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	return string(output)
}

func TestSanitizedLoginError(t *testing.T) {
	tests := []struct {
		name   string
		output string
		want   string
	}{
		{
			name:   "keeps last error line and redacts token",
			output: "WARNING! something\nError response from daemon: denied: token secret-access-token rejected\n\n",
			want:   "Error response from daemon: denied: token ******** rejected",
		},
		{
			name:   "empty output",
			output: " \n\n",
			want:   "",
		},
		{
			name:   "truncates long line",
			output: strings.Repeat("a", maxLoginErrorLength+10),
			want:   strings.Repeat("a", maxLoginErrorLength) + "...",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := sanitizedLoginError([]byte(tt.output), "secret-access-token"); got != tt.want {
				t.Fatalf("sanitizedLoginError() = %q, want %q", got, tt.want)
			}
		})
	}
}
