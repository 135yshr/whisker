package codegen_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/codegen"
	"github.com/135yshr/whisker/pkg/dialect"
)

// A parameter named like an `import go` package made `url.hostname()` a call into
// the package, and the build failed on a generated name. It is refused where
// the parameter is, with the way out.
func TestAParameterNamedLikeAGoPackageIsRefused(t *testing.T) {
	tests := map[string]string{
		"a function": "import go \"net/url\"\n\nfn hostOf(url Dict) String {\n  url.hostname()\n}\n",
		"a lambda":   "import go \"net/url\"\n\nf := fn(url) { url.hostname() }\n",
	}
	for name, src := range tests {
		t.Run(name, func(t *testing.T) {
			g := codegen.New()
			g.SetDialect(dialect.Whisker)
			_, err := g.Generate(parseWhisker(t, src))
			if err == nil || !strings.Contains(err.Error(), "shadows imported package") {
				t.Errorf("got %v, want a shadowing error", err)
			}
		})
	}

	// Tagged, the package is out of the way.
	src := "import go u \"net/url\"\n\nfn hostOf(url Dict) String {\n  url.hostname()\n}\n"
	g := codegen.New()
	g.SetDialect(dialect.Whisker)
	if _, err := g.Generate(parseWhisker(t, src)); err != nil {
		t.Errorf("tagged import was refused: %v", err)
	}
}
