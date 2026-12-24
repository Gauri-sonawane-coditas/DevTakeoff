package redact

import (
	"strings"
	"testing"
)

func TestDotenv(t *testing.T) {
	in := strings.Join([]string{
		"# comment with PASSWORD=not-a-value",
		"PORT=8080",
		"export API_TOKEN=abc123",
		`DB_PASSWORD="s3cret"`,
		"DB_PASSWORD_FILE=",
		"JWT_SECRET=${SECRET_FROM_VAULT}",
		"DATABASE_URL=postgres://shop:hunter2@db:5432/shop",
		"EMPTY_KEY=",
		"",
	}, "\n")
	want := strings.Join([]string{
		"# comment with PASSWORD=not-a-value",
		"PORT=8080",
		"export API_TOKEN=",
		"DB_PASSWORD=",
		"DB_PASSWORD_FILE=",
		"JWT_SECRET=${SECRET_FROM_VAULT}",
		"DATABASE_URL=postgres://shop:@db:5432/shop",
		"EMPTY_KEY=",
		"",
	}, "\n")
	if got := Config(Dotenv, in); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestYAML(t *testing.T) {
	in := "db:\n  host: localhost\n  password: hunter2\n  url: redis://:pw@cache:6379\nprivate_key: |\n  -----BEGIN-----\n  abc\n\nport: 80\nitems:\n  - token: abc\nPG_PASSWORD: ${POSTGRES_PASSWORD:-shop}\n"
	want := "db:\n  host: localhost\n  password: \"\"\n  url: redis://:@cache:6379\nprivate_key: |\n\n\n\nport: 80\nitems:\n  - token: \"\"\nPG_PASSWORD: ${POSTGRES_PASSWORD:-shop}\n"
	if got := Config(YAML, in); got != want {
		t.Fatalf("got:\n%q\nwant:\n%q", got, want)
	}
}

func TestJSONAndTOML(t *testing.T) {
	j := "{\n  \"name\": \"shop\",\n  \"apiKey\": \"abc\",\n  \"nested\": {\n    \"password\": \"x\",\n    \"port\": 8080\n  },\n  \"dsn\": \"mysql://u:pw@h/db\"\n}\n"
	wantJ := "{\n  \"name\": \"shop\",\n  \"apiKey\": \"\",\n  \"nested\": {\n    \"password\": \"\",\n    \"port\": 8080\n  },\n  \"dsn\": \"mysql://u:@h/db\"\n}\n"
	if got := Config(JSON, j); got != wantJ {
		t.Fatalf("json got:\n%s\nwant:\n%s", got, wantJ)
	}
	toml := "[db]\nhost = \"h\"\npassword = \"pw\"\n"
	wantT := "[db]\nhost = \"h\"\npassword = \"\"\n"
	if got := Config(TOML, toml); got != wantT {
		t.Fatalf("toml got:\n%s\nwant:\n%s", got, wantT)
	}
}

func TestKeepsWindowsLineEndingsAndUnknownFormats(t *testing.T) {
	if got := Config(Dotenv, "A_TOKEN=x\r\nB=1\r\n"); got != "A_TOKEN=\r\nB=1\r\n" {
		t.Fatalf("got %q", got)
	}
	if got := Config("go", "password := \"x\""); got != "password := \"x\"" {
		t.Fatalf("unknown formats must pass through, got %q", got)
	}
}

func TestNoSecretSurvives(t *testing.T) {
	in := "A_PASSWORD=one\nB_TOKEN='two'\nC=postgres://u:three@h/d\n"
	got := Config(Dotenv, in)
	for _, leak := range []string{"one", "two", "three"} {
		if strings.Contains(got, leak) {
			t.Fatalf("%q leaked: %s", leak, got)
		}
	}
}
