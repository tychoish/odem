package ep

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/tychoish/odem/pkg/odemcli"
)

func TestSecretaryCLIHelpAndAliases(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{
		{"odem", "secretary", "--help"},
		{"odem", "sec", "--help"},
		{"odem", "secretary"},
	} {
		var buf bytes.Buffer
		if err := odemcli.Run(context.Background(), &RootCmd{}, args, &buf); err != nil {
			t.Fatalf("%v failed: %v", args, err)
		}
		for _, want := range []string{"new", "list", "log", "redline", "show", "export", "import", "format"} {
			if !strings.Contains(buf.String(), want) {
				t.Errorf("%v help missing %q:\n%s", args, want, buf.String())
			}
		}
	}
}
