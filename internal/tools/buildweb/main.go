// Command buildweb bundles web/src into web/static. esbuild is a Go library, so
// the front end builds with the Go toolchain alone.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/evanw/esbuild/pkg/api"
)

const banner = "/* Built from web/src by make web. Do not edit. */"

func main() {
	watch := flag.Bool("watch", false, "rebuild when a source changes")
	flag.Parse()
	if err := run(*watch); err != nil {
		fmt.Fprintln(os.Stderr, "buildweb:", err)
		os.Exit(1)
	}
}

func run(watch bool) error {
	opts := api.BuildOptions{
		EntryPointsAdvanced: []api.EntryPoint{
			{InputPath: "web/src/ts/app.ts", OutputPath: "js/app"},
			{InputPath: "web/src/ts/sw.ts", OutputPath: "js/sw"},
			{InputPath: "web/src/ts/api-docs.ts", OutputPath: "js/api-docs"},
			{InputPath: "web/src/css/app.css", OutputPath: "css/app"},
			{InputPath: "web/src/css/api-docs.css", OutputPath: "css/api-docs"},
		},
		Outdir:            "web/static",
		Bundle:            true,
		Write:             true,
		MinifyWhitespace:  true,
		MinifySyntax:      true,
		MinifyIdentifiers: true,
		LegalComments:     api.LegalCommentsNone,
		Format:            api.FormatIIFE,
		// light-dark() and @layer have to reach the browser as written.
		Target:      api.ES2022,
		TreeShaking: api.TreeShakingTrue,
		Charset:     api.CharsetUTF8,
		LogLevel:    api.LogLevelInfo,
		Banner:      map[string]string{"js": banner, "css": banner},
		Plugins:     []api.Plugin{versioned("web")},
	}
	if !watch {
		if res := api.Build(opts); len(res.Errors) > 0 {
			return fmt.Errorf("%d errors", len(res.Errors))
		}
		return nil
	}
	ctx, err := api.Context(opts)
	if err != nil {
		return err
	}
	defer ctx.Dispose()
	if err := ctx.Watch(api.WatchOptions{}); err != nil {
		return err
	}
	select {}
}

// versioned gives url(/static/...) the same ?v= the templates use, so a font
// preloaded by a page is the one its stylesheet asks for.
func versioned(root string) api.Plugin {
	return api.Plugin{Name: "versioned", Setup: func(b api.PluginBuild) {
		b.OnResolve(api.OnResolveOptions{Filter: "^/static/"}, func(a api.OnResolveArgs) (api.OnResolveResult, error) {
			src, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(a.Path, "/"))))
			if err != nil {
				return api.OnResolveResult{}, err
			}
			sum := sha256.Sum256(src)
			return api.OnResolveResult{Path: a.Path + "?v=" + hex.EncodeToString(sum[:])[:12], External: true}, nil
		})
	}}
}
