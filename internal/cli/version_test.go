package cli

import (
	"bytes"
	"encoding/json"
	"regexp"
	"testing"

	"github.com/thilob97/heddle/internal/store"
)

// TestVersionJSONIstDerHandshake hält die Felder fest, die heddle-tui und die
// Mods beim Start lesen.
func TestVersionJSONIstDerHandshake(t *testing.T) {
	var out bytes.Buffer
	if err := cmdVersion([]string{"--json"}, Env{Stdout: &out}); err != nil {
		t.Fatal(err)
	}
	var data struct {
		Name     string   `json:"name"`
		Version  string   `json:"version"`
		Schema   int      `json:"schema"`
		Contract string   `json:"contract"`
		Features []string `json:"features"`
	}
	if err := json.Unmarshal(out.Bytes(), &data); err != nil {
		t.Fatalf("kein JSON: %v\n%s", err, out.String())
	}
	if data.Name != "heddle" || data.Version == "" || data.Schema != store.SchemaVersion {
		t.Fatalf("Felder: %+v", data)
	}
	if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(data.Contract) || data.Contract != ContractHash() {
		t.Fatalf("Vertrags-Hash: %q", data.Contract)
	}
	want := map[string]bool{"criteria": false, "version_json": false}
	for _, feature := range data.Features {
		if _, ok := want[feature]; ok {
			want[feature] = true
		}
	}
	for feature, found := range want {
		if !found {
			t.Fatalf("Fähigkeit %s fehlt: %v", feature, data.Features)
		}
	}
	out.Reset()
	if err := cmdVersion(nil, Env{Stdout: &out}); err != nil || !bytes.HasPrefix(out.Bytes(), []byte("heddle ")) {
		t.Fatalf("Textausgabe: %v %q", err, out.String())
	}
}
