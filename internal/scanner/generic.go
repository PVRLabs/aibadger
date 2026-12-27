package scanner

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/PVRLabs/aibadger/internal/defaults"
	"github.com/PVRLabs/aibadger/internal/dirpolicy"
	"github.com/PVRLabs/aibadger/internal/filekind"
	"github.com/PVRLabs/aibadger/internal/model"
)

const maxGenericPackageFiles = 10

var genericExtensionLanguages = map[string]string{
	".go":       "Go",
	".java":     "Java",
	".py":       "Python",
	".js":       "JavaScript",
	".jsx":      "JavaScript",
	".mjs":      "JavaScript",
	".cjs":      "JavaScript",
	".ts":       "TypeScript",
	".tsx":      "TypeScript",
	".mts":      "TypeScript",
	".cts":      "TypeScript",
	".cpp":      "C++",
	".cc":       "C++",
	".cxx":      "C++",
	".c":        "C",
	".rs":       "Rust",
	".rb":       "Ruby",
	".php":      "PHP",
	".cs":       "C#",
	".kt":       "Kotlin",
	".kts":      "Kotlin",
	".swift":    "Swift",
	".ads":      "Ada",
	".adb":      "Ada",
	".ada":      "Ada",
	".cbl":      "COBOL",
	".cob":      "COBOL",
	".cobol":    "COBOL",
	".ccp":      "COBOL",
	".cpy":      "COBOL",
	".jcl":      "JCL",
	".sv":       "SystemVerilog",
	".svh":      "SystemVerilog",
	".vhd":      "VHDL",
	".vhdl":     "VHDL",
	".f77":      "Fortran",
	".f90":      "Fortran",
	".f95":      "Fortran",
	".f03":      "Fortran",
	".f08":      "Fortran",
	".fpp":      "Fortran",
	".ftn":      "Fortran",
	".pli":      "PL/I",
	".pl1":      "PL/I",
	".rpgle":    "RPG",
	".sqlrpgle": "RPG",
	".rpgleinc": "RPG",
	".sqlrpg":   "RPG",
	".clle":     "IBM CL",
	".clp":      "IBM CL",
	".clp38":    "IBM CL",
	".abap":     "ABAP",
}

// GenericDetector handles projects with no specific structure (e.g., Python, simple Go, etc.)
type GenericDetector struct {
	reportPath      string
	maxTopFiles     int
	Exclusions      map[string]bool
	maxFilesPerDir  int
	maxTotalFiles   int
	directoryPolicy dirpolicy.Policy
}

// NewGenericDetector creates a new GenericDetector.
func NewGenericDetector(directoryPolicies ...dirpolicy.Policy) *GenericDetector {
	directoryPolicy := dirpolicy.Resolve(directoryPolicies...)

	return &GenericDetector{
		Exclusions: cloneExclusions(commonIgnoredDirs,
			".idea",
			".mypy_cache",
			".pytest_cache",
			".ruff_cache",
			".venv",
			".vscode",
			"__pycache__",
			"bin",
			"coverage",
			"dist",
			"vendor",
			"venv",
		),
		directoryPolicy: directoryPolicy,
	}
}

// Detect walks the directory and builds a single-module topology by grouping files into packages based on their directory.
func (d *GenericDetector) Detect(root string) ([]model.Module, error) {
	module := model.Module{
		Name:        filepath.Base(root),
		Path:        root,
		Language:    "Generic",
		SourceRoots: []model.SourceRoot{},
	}

	sourceRoot := model.SourceRoot{
		Path:     root,
		Packages: []model.Package{},
	}

	packages := make(map[string]*model.Package)
	extCounts := make(map[string]int)

	err := d.walkFiles(root, func(path string, entry os.DirEntry, info os.FileInfo) {
		if shouldOmitFile(root, path, entry.Name(), d.directoryPolicy) {
			return
		}
		recordGenericFile(root, path, entry.Name(), info.Size(), packages, extCounts, d.maxTopFiles)
	})

	if err != nil {
		return nil, err
	}

	// Guess language
	module.Language = d.guessLanguage(extCounts)

	// Convert packages map to slice
	for _, pkg := range packages {
		sourceRoot.Packages = append(sourceRoot.Packages, *pkg)
		sourceRoot.FileCount += pkg.FileCount
		module.FileCount += pkg.FileCount
		for _, file := range pkg.TopFiles {
			module.TopFiles = addGenericTopFile(module.TopFiles, file, maxGenericPackageFiles)
		}
		for _, file := range pkg.AuxFiles {
			module.AuxFiles = addAuxFile(module.AuxFiles, file, maxGenericPackageFiles)
		}
	}
	if len(module.TopFiles) > 0 {
		module.Heaviest = heaviestFromSummary(module.TopFiles[0])
	}

	module.SourceRoots = append(module.SourceRoots, sourceRoot)

	return []model.Module{module}, nil
}

// walkFiles supplies the bounded, deterministic traversal shared by the full
// Generic fallback and mixed-repository source coverage.
func (d *GenericDetector) walkFiles(root string, visit func(string, os.DirEntry, os.FileInfo)) error {
	var perDirFiles map[string]int
	if d.maxFilesPerDir > 0 {
		perDirFiles = make(map[string]int)
	}
	maxTotalFiles := d.maxTotalFiles
	if maxTotalFiles <= 0 {
		maxTotalFiles = defaults.MaxTotalScanFiles
	}
	totalProcessed := 0

	return walkDiscoveryDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || path == d.reportPath {
			return nil
		}
		if d.maxFilesPerDir > 0 {
			dir := filepath.Dir(path)
			perDirFiles[dir]++
			if perDirFiles[dir] > d.maxFilesPerDir {
				if entry.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
		}
		if entry.IsDir() {
			if shouldSkipDir(entry.Name(), d.Exclusions, d.directoryPolicy) {
				return filepath.SkipDir
			}
			return nil
		}
		totalProcessed++
		if totalProcessed > maxTotalFiles {
			return filepath.SkipAll
		}
		info, infoErr := entry.Info()
		if infoErr == nil {
			visit(path, entry, info)
		}
		return nil
	}, d.directoryPolicy, root)
}

func recordGenericFile(root, path, name string, size int64, packages map[string]*model.Package, extCounts map[string]int, topLimits ...int) {
	relPath := relativePath(root, path)
	dir := relativeDirFromFile(root, path)
	pkg := getOrCreateGenericPackage(packages, dir)
	kind := filekind.Classify(path)

	ext := strings.ToLower(filepath.Ext(path))
	if ext != "" && kind == model.FileKindSource {
		extCounts[ext]++
	}

	pkg.FileCount++
	file := model.FileSummary{
		Name: name,
		Path: relPath,
		Size: size,
		Kind: kind,
	}
	if kind == model.FileKindAsset || kind == model.FileKindBinary {
		pkg.AuxFiles = addAuxFile(pkg.AuxFiles, file, maxGenericPackageFiles)
	} else {
		pkg.TopFiles = addGenericTopFile(pkg.TopFiles, file, genericPackageTopFileLimit(dir, topLimits...))
	}
	if len(pkg.TopFiles) > 0 {
		pkg.Heaviest = heaviestFromSummary(pkg.TopFiles[0])
	}
}

func addGenericTopFile(files []model.FileSummary, file model.FileSummary, limit int) []model.FileSummary {
	files = append(files, file)
	sort.Slice(files, func(i, j int) bool {
		if genericTopFileRank(files[i]) != genericTopFileRank(files[j]) {
			return genericTopFileRank(files[i]) < genericTopFileRank(files[j])
		}
		if fileKindRank(files[i].Kind) != fileKindRank(files[j].Kind) {
			return fileKindRank(files[i].Kind) < fileKindRank(files[j].Kind)
		}
		if files[i].Size == files[j].Size {
			return files[i].Path < files[j].Path
		}
		return files[i].Size > files[j].Size
	})
	if len(files) > limit {
		return files[:limit]
	}
	return files
}

func genericTopFileRank(file model.FileSummary) int {
	if isTextControlFile(file.Name) || isConfigFileName(file.Name) {
		return 0
	}
	return 1
}

func getOrCreateGenericPackage(packages map[string]*model.Package, dir string) *model.Package {
	if pkg, ok := packages[dir]; ok {
		return pkg
	}

	pkg := &model.Package{
		Path:      dir,
		Name:      dir,
		FileCount: 0,
	}
	packages[dir] = pkg
	return pkg
}

// guessLanguage determines the primary language based on a frequency map of file extensions.
func (d *GenericDetector) guessLanguage(counts map[string]int) string {
	languageCounts := make(map[string]int)
	for ext, count := range counts {
		if language, ok := genericExtensionLanguages[strings.ToLower(ext)]; ok {
			languageCounts[language] += count
		}
	}

	languages := make([]string, 0, len(languageCounts))
	for language := range languageCounts {
		languages = append(languages, language)
	}
	sort.Strings(languages)

	maxCount := 0
	lang := "Generic"
	for _, language := range languages {
		if languageCounts[language] > maxCount {
			maxCount = languageCounts[language]
			lang = language
		}
	}
	return lang
}
