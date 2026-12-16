package portal

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/abchw517/kube-aiops/api/internal/config"
)

func TestRemoteRegistrationIgnoresOnlyKnownLegacyFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "clusters.json")
	for _, test := range []struct {
		fields string
		valid  bool
	}{
		{"", true},
		{`,"K8sGPTNamespace":"old","K8sGPTName":"instance"`, true},
		{`,"Unrecognized":"value"`, false},
	} {
		raw := `[{"ID":"dev","APIURL":"https://dev.example.org","TokenFile":"/test/token","CAFile":"/test/ca"` + test.fields + `}]`
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		_, err := loadClusters(path, testBackend{}, config.Config{})
		if (err == nil) != test.valid {
			t.Fatalf("fields %s: unexpected error %v", test.fields, err)
		}
	}
}
