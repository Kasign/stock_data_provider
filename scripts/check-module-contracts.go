package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const moduleImportPrefix = "example.com/stock-analysis-flow/internal/"

type sourceFile struct {
	path string
	file *ast.File
}

type goPackage struct {
	importPath string
	module     string
	name       string
	files      []sourceFile
}

type businessSchema struct {
	id     string
	owner  string
	path   string
	digest string
}

func main() {
	strict := false
	for _, arg := range os.Args[1:] {
		if arg == "--strict" {
			strict = true
		} else {
			fmt.Fprintf(os.Stderr, "unknown argument: %s\n", arg)
			os.Exit(2)
		}
	}

	root, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}

	apiIssues, err := findExportedBootstrapFunctionLeaks(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	schemaIssues, err := findDuplicateBusinessSchemas(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}

	for _, issue := range apiIssues {
		fmt.Printf("Bootstrap API 未被包外消费：%s\n", issue)
	}
	for _, issue := range schemaIssues {
		fmt.Printf("重复业务 Schema：%s\n", issue)
	}
	fmt.Printf("Bootstrap 导出函数检查：%d 项；重复业务 Schema 检查：%d 项\n",
		len(apiIssues), len(schemaIssues))

	if strict && (len(apiIssues) > 0 || len(schemaIssues) > 0) {
		os.Exit(1)
	}
}

func findExportedBootstrapFunctionLeaks(root string) ([]string, error) {
	packages, err := parseInternalPackages(root)
	if err != nil {
		return nil, err
	}

	var issues []string
	for _, owner := range packages {
		if !strings.HasSuffix(owner.importPath, "/bootstrap") ||
			owner.module == "server" || owner.module == "platform" {
			continue
		}
		for _, name := range exportedTopLevelFunctions(owner) {
			if hasExternalPackageFunctionConsumer(packages, owner, name) {
				continue
			}
			issues = append(issues, owner.importPath+"."+name+
				" 已导出，但没有包外消费者（生产或集成测试）")
		}
	}
	sort.Strings(issues)
	return issues, nil
}

// parseInternalPackages excludes ordinary unit tests but deliberately includes *_integration_test.go.\n// The export guard proves package-outside use (production or integration), not production-only use.\nfunc parseInternalPackages(root string) ([]*goPackage, error) {
	internalRoot := filepath.Join(root, "internal")
	byPackage := make(map[string]*goPackage)
	err := filepath.WalkDir(internalRoot, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || filepath.Ext(path) != ".go" ||
			(strings.HasSuffix(path, "_test.go") && !strings.HasSuffix(path, "_integration_test.go")) ||
			strings.Contains(filepath.ToSlash(path), "/testdata/") ||
			strings.Contains(filepath.ToSlash(path), "/testutil/") {
			return nil
		}

		rel, err := filepath.Rel(internalRoot, filepath.Dir(path))
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "." {
			return nil
		}
		module := strings.Split(rel, "/")[0]
		importPath := moduleImportPrefix + rel
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}

		packageKey := filepath.Dir(path) + "|" + file.Name.Name
		pkg := byPackage[packageKey]
		if pkg == nil {
			packageImportPath := importPath
			if strings.HasSuffix(file.Name.Name, "_test") {
				packageImportPath += "#external-test"
			}
			pkg = &goPackage{importPath: packageImportPath, module: module, name: file.Name.Name}
			byPackage[packageKey] = pkg
		} else if pkg.name != file.Name.Name {
			return fmt.Errorf("inconsistent package names in %s: %s and %s",
				filepath.Dir(path), pkg.name, file.Name.Name)
		}
		pkg.files = append(pkg.files, sourceFile{path: path, file: file})
		return nil
	})
	if err != nil {
		return nil, err
	}

	packages := make([]*goPackage, 0, len(byPackage))
	for _, pkg := range byPackage {
		packages = append(packages, pkg)
	}
	sort.Slice(packages, func(i, j int) bool {
		return packages[i].importPath < packages[j].importPath
	})
	return packages, nil
}

func exportedTopLevelFunctions(pkg *goPackage) []string {
	seen := make(map[string]struct{})
	for _, source := range pkg.files {
		if strings.HasSuffix(source.path, "_test.go") {
			continue
		}
		for _, declaration := range source.file.Decls {
			fn, ok := declaration.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || !ast.IsExported(fn.Name.Name) {
				continue
			}
			seen[fn.Name.Name] = struct{}{}
		}
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func hasExternalPackageFunctionConsumer(packages []*goPackage, owner *goPackage, functionName string) bool {
	for _, consumer := range packages {
		if consumer.importPath == owner.importPath {
			continue
		}
		for _, source := range consumer.files {
			for _, imported := range source.file.Imports {
				importPath, err := strconv.Unquote(imported.Path.Value)
				if err != nil || importPath != owner.importPath {
					continue
				}
				alias := owner.name
				if imported.Name != nil {
					alias = imported.Name.Name
				}
				if alias == "_" {
					continue
				}
				if selectorReferences(source.file, alias, functionName) {
					return true
				}
			}
		}
	}
	return false
}

func selectorReferences(file *ast.File, alias, symbol string) bool {
	found := false
	ast.Inspect(file, func(node ast.Node) bool {
		if found {
			return false
		}
		switch alias {
		case ".":
			identifier, ok := node.(*ast.Ident)
			if ok && identifier.Name == symbol {
				found = true
			}
		default:
			selector, ok := node.(*ast.SelectorExpr)
			if !ok || selector.Sel.Name != symbol {
				return true
			}
			qualifier, ok := selector.X.(*ast.Ident)
			if ok && qualifier.Name == alias {
				found = true
			}
		}
		return !found
	})
	return found
}

func findDuplicateBusinessSchemas(root string) ([]string, error) {
	schemas, err := collectBusinessSchemas(root)
	if err != nil {
		return nil, err
	}

	byID := make(map[string][]businessSchema)
	for _, schema := range schemas {
		byID[schema.id] = append(byID[schema.id], schema)
	}

	var issues []string
	for id, entries := range byID {
		owners := make(map[string][]businessSchema)
		for _, entry := range entries {
			owners[entry.owner] = append(owners[entry.owner], entry)
		}
		if len(owners) > 1 {
			var descriptions []string
			for owner, files := range owners {
				paths := make([]string, 0, len(files))
				for _, file := range files {
					paths = append(paths, filepath.ToSlash(file.path))
				}
				sort.Strings(paths)
				descriptions = append(descriptions, owner+" ["+strings.Join(paths, ", ")+"]")
			}
			sort.Strings(descriptions)
			issues = append(issues, id+" 被多个模块声明："+strings.Join(descriptions, "; "))
			continue
		}

		for owner, files := range owners {
			digests := make(map[string][]string)
			for _, file := range files {
				digests[file.digest] = append(digests[file.digest], filepath.ToSlash(file.path))
			}
			if len(digests) > 1 {
				var paths []string
				for _, sameOwnerFiles := range digests {
					paths = append(paths, sameOwnerFiles...)
				}
				sort.Strings(paths)
				issues = append(issues, id+" 在模块 "+owner+" 内存在内容不一致的重复副本："+strings.Join(paths, ", "))
			}
		}
	}
	sort.Strings(issues)
	return issues, nil
}

func collectBusinessSchemas(root string) ([]businessSchema, error) {
	var result []businessSchema
	for _, base := range []string{"internal", "doc"} {
		baseDir := filepath.Join(root, base)
		if _, err := os.Stat(baseDir); os.IsNotExist(err) {
			continue
		}
		err := filepath.WalkDir(baseDir, func(path string, entry os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() || filepath.Ext(path) != ".json" {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			parts := strings.Split(filepath.ToSlash(rel), "/")
			if len(parts) < 3 || !containsPathSegment(parts, "schema") {
				return nil
			}
			owner := parts[1]
			if owner == "server" || owner == "platform" || owner == "contract" {
				return nil
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			var document map[string]any
			if err := json.Unmarshal(raw, &document); err != nil {
				return nil
			}
			id, ok := document["$id"].(string)
			if !ok || strings.TrimSpace(id) == "" {
				return nil
			}
			canonical, err := json.Marshal(document)
			if err != nil {
				return err
			}
			digest := sha256.Sum256(canonical)
			result = append(result, businessSchema{
				id: id, owner: owner, path: rel, digest: hex.EncodeToString(digest[:]),
			})
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return result, nil
}

func containsPathSegment(parts []string, wanted string) bool {
	for _, part := range parts {
		if part == wanted {
			return true
		}
	}
	return false
}
