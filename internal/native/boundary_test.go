package native

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// boundaryCalls are the standard library calls that bring outside bytes into
// a Go string. Only boundary.go may make them; everything else uses its
// wrappers, which decode the bytes as Node does.
var boundaryCalls = map[string]bool{
	"os.Getenv": true, "os.LookupEnv": true, "os.Environ": true, "os.Args": true, "os.ReadFile": true,
	"os.ReadDir": true, "os.Getwd": true, "os.Executable": true, "os.Stdin": true, "io.ReadAll": true,
	"filepath.EvalSymlinks": true, "unix.Getwd": true, "syscall.Getenv": true, "syscall.Environ": true,
	// exec looks a program up through the raw PATH.
	"exec.Command": true, "exec.CommandContext": true, "exec.LookPath": true,
}

// reviewedConversions are the functions outside boundary.go allowed a
// string(x) conversion of a non-literal value, with the reason.
var reviewedConversions = map[string]string{
	"files.go:readTaskFile":               "bytes checked with utf8.Valid first (Node's fatal decoder)",
	"scoring.go:readReviewEvidence":       "blob checked with utf8.Valid first",
	"taskwrite.go:readEvidence":           "blob checked with utf8.Valid first",
	"taskwrite.go:assertElevatedClose":    "blob checked with utf8.Valid first",
	"util.go:toNumber":                    "a rune of an already decoded string",
	"statsreport.go:backupPathRule":       "filepath.Separator, a rune",
	"evidencecheck.go:completionEvidence": "filepath.Separator, a rune",
	"realpath_darwin.go:canonicalCase":    "passed to decodedPath",
	"getwd_unix.go:getwd":                 "passed to decodedPath",
	"getwd_other.go:getwd":                "passed to decodedPath",
}

// A PATH that is not UTF-8 is searched as the raw directories it names
// (Workkeel 2.x handed it to Node, which searched the decoded ones): Git is
// found and runs.
func TestGitLookupWithRawPath(t *testing.T) {
	t.Setenv("PATH", "/nonexistent/bin-\xff:"+os.Getenv("PATH"))
	_, err := readNativeGit(t.TempDir(), "rev-parse", "--show-toplevel")
	if err == nil || isStop(err) || !strings.Contains(err.Error(), "not a git repository") {
		t.Fatalf("error %v, want Git's own error outside a repository", err)
	}
}

// TestInputBoundary fails when code outside boundary.go reads arguments,
// environment, files as text, directory names, resolved paths or the working
// directory directly, or converts bytes to a string without the decoder.
func TestInputBoundary(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var problems []string
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") || name == "boundary.go" {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		file, err := parser.ParseFile(fset, name, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			fn, _ := decl.(*ast.FuncDecl)
			scope := name + ":"
			if fn != nil {
				scope += fn.Name.Name
			}
			ast.Inspect(decl, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.SelectorExpr:
					pkg, ok := x.X.(*ast.Ident)
					if !ok {
						break
					}
					call := pkg.Name + "." + x.Sel.Name
					// getwd_*.go read the working directory and decode it.
					getwd := strings.HasPrefix(name, "getwd_") && (call == "unix.Getwd" || call == "os.Getwd")
					if boundaryCalls[call] && !getwd {
						problems = append(problems, fset.Position(x.Pos()).String()+": "+call+" outside boundary.go")
					}
				case *ast.CallExpr:
					if id, ok := x.Fun.(*ast.Ident); ok && id.Name == "string" && len(x.Args) == 1 {
						if _, literal := x.Args[0].(*ast.BasicLit); !literal {
							if _, reviewed := reviewedConversions[scope]; !reviewed {
								problems = append(problems, fset.Position(x.Pos()).String()+": string(...) conversion in "+scope+" bypasses utf8String")
							}
						}
					}
					if sel, ok := x.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "String" && len(x.Args) == 0 {
						if id, ok := sel.X.(*ast.Ident); ok && (id.Name == "stdout" || id.Name == "stderr") {
							problems = append(problems, fset.Position(x.Pos()).String()+": "+id.Name+".String() bypasses utf8String")
						}
					}
				}
				return true
			})
		}
	}
	sort.Strings(problems)
	for _, p := range problems {
		t.Error(p)
	}
}
