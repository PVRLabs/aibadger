package protocol

// This file owns prompt formatting for project topology and extracted code
// context, including truncation metadata and prompt instruction text.

import (
	"fmt"
	pathpkg "path"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/PVRLabs/aibadger/internal/defaults"
	"github.com/PVRLabs/aibadger/internal/filegroups"
	"github.com/PVRLabs/aibadger/internal/model"
)

const maxTopologyModules = 50

const topologyTruncationMarker = "... [Truncated due to size limit] ...\n"

// Formatter handles Schema A and B generation.
type Formatter struct {
	MaxPackages            int // 0 means no limit
	MaxContextFileBytes    int // 0 means no limit
	MaxTopologyPromptBytes int // 0 means no limit
	MaxPromptTwoBytes      int // 0 means no limit
	Focus                  Focus
	Instructions           PromptInstructions
	customInstructions     bool
}

// NewFormatter creates a new Formatter instance.
func NewFormatter() *Formatter {
	return &Formatter{
		MaxContextFileBytes:    defaults.MaxContextFileBytes,
		MaxTopologyPromptBytes: defaults.MaxTopologyPromptBytes,
		MaxPromptTwoBytes:      defaults.MaxPromptTwoBytes,
		Focus:                  FocusCode,
		Instructions:           DefaultInstructions,
	}
}

// SetFocus updates the prompt framing preset while preserving custom
// instructions when the caller has already overridden the prompt text.
func (f *Formatter) SetFocus(focus Focus) {
	if f == nil {
		return
	}
	f.Focus = NormalizeFocus(focus)
	if f.customInstructions {
		return
	}
	f.Instructions = InstructionsForFocus(f.Focus)
}

// SetPromptInstructions overrides the prompt text and marks it as custom so
// future focus changes do not clobber the caller-provided contract.
func (f *Formatter) SetPromptInstructions(instr PromptInstructions) {
	if f == nil {
		return
	}
	f.Instructions = instr
	f.customInstructions = true
}

// TaggedFile represents a user-selected file with its resolution metadata.
type TaggedFile struct {
	Path    string
	IsLocal bool
}

// GenerateSchemaA builds Prompt 1: Topology for the LLM.
func (f *Formatter) GenerateSchemaA(t *model.ProjectTopology, query string) string {
	return f.GenerateSchemaAWithTaggedFiles(t, query, nil)
}

// SchemaAMinimumOverheadBytes returns the unavoidable serialized Prompt 1
// bytes for a focus when the task and topology package list are empty.
func SchemaAMinimumOverheadBytes(focus Focus) int {
	formatter := NewFormatter()
	formatter.SetFocus(focus)
	formatter.MaxTopologyPromptBytes = -1
	return len(formatter.GenerateSchemaA(&model.ProjectTopology{}, ""))
}

// GenerateTopology builds the standalone formatted topology used by Schema A.
func (f *Formatter) GenerateTopology(t *model.ProjectTopology) string {
	return f.generateTopology(t, nil, 0)
}

// GenerateSchemaAWithTaggedFiles builds Prompt 1: Topology and appends a
// user-selected tagged-files section when paths are supplied.
func (f *Formatter) GenerateSchemaAWithTaggedFiles(t *model.ProjectTopology, query string, taggedFiles []TaggedFile) string {
	instr := f.currentInstructions()
	footer := fmt.Sprintf(instr.SchemaAConstraint, query)
	return f.generateTopology(t, taggedFiles, len(footer)) + footer
}

func (f *Formatter) generateTopology(t *model.ProjectTopology, taggedFiles []TaggedFile, reservedBytes int) string {
	var topologyHeader strings.Builder
	f.writeTopologySection(&topologyHeader, t, 0)
	topologyHeaderStr := topologyHeader.String()
	sourceHeader := "\n[SOURCE TREE]\n"

	var packages []string
	var packagePaths []string
	for _, pkg := range schemaATopologyPackages(t) {
		line := formatPackageLine(pkg)
		if line == "" {
			continue
		}
		packages = append(packages, line)
		packagePaths = append(packagePaths, pkg.Path)
	}

	var etcBuilder strings.Builder
	f.writeExternalContextSection(&etcBuilder, t)
	f.writeTaggedFilesSection(&etcBuilder, taggedFiles)
	etcBuilder.WriteString("\n")
	etcStr := etcBuilder.String()

	keep := len(packages)
	if f.MaxPackages > 0 && keep > f.MaxPackages {
		keep = f.MaxPackages
	}
	available := 0
	showTruncationMarker := keep < len(packages)
	if f.MaxTopologyPromptBytes > 0 {
		fixedSize := len(topologyHeaderStr) + len(sourceHeader) + len(etcStr) + reservedBytes
		available = f.MaxTopologyPromptBytes - fixedSize
		if available < 0 {
			available = 0
		}
		bodySize := 0
		for i := 0; i < keep; i++ {
			bodySize += len(packages[i]) + 1
		}
		if bodySize > available {
			// Remove supplemental additions to existing lines before truncating
			// source packages. HTML-only packages already follow those lines.
			baseline := make(map[string]string)
			for _, base := range schemaATopologyPackages(t, false) {
				if line := formatPackageLine(base); line != "" {
					baseline[base.Path] = line
				}
			}
			for i := 0; i < keep; i++ {
				if line, ok := baseline[packagePaths[i]]; ok {
					bodySize += len(line) - len(packages[i])
					packages[i] = line
				}
			}
		}
		for keep > 0 && bodySize > available {
			keep--
			bodySize -= len(packages[keep]) + 1
		}
		available -= bodySize
		showTruncationMarker = keep < len(packages) && available >= len(topologyTruncationMarker)
	}
	if showTruncationMarker && f.MaxTopologyPromptBytes > 0 {
		available -= len(topologyTruncationMarker)
	}

	moduleSection := ""
	modules := structuralModules(t)
	if len(modules) > 1 {
		if f.MaxTopologyPromptBytes <= 0 {
			moduleSection = formatModuleSection(modules, 0)
		} else if available > 0 {
			moduleSection = formatModuleSection(modules, available)
		}
	}

	var result strings.Builder
	result.WriteString(topologyHeaderStr)
	result.WriteString(moduleSection)
	result.WriteString(sourceHeader)
	for i := 0; i < keep; i++ {
		result.WriteString(packages[i])
		result.WriteString("\n")
	}
	if showTruncationMarker {
		result.WriteString(topologyTruncationMarker)
	}
	result.WriteString(etcStr)

	return result.String()
}

type topologyModule struct {
	path     string
	language string
}

func structuralModules(t *model.ProjectTopology) []topologyModule {
	if t == nil {
		return nil
	}
	type moduleLanguages struct {
		language string
		conflict bool
	}
	languagesByPath := make(map[string]*moduleLanguages, len(t.Modules))
	for _, module := range t.Modules {
		if module.Coverage {
			continue
		}
		modulePath := strings.ReplaceAll(strings.TrimSpace(module.Path), "\\", "/")
		if modulePath == "" {
			modulePath = "."
		} else {
			if pathpkg.IsAbs(modulePath) || (len(modulePath) >= 2 && modulePath[1] == ':') {
				continue
			}
			modulePath = pathpkg.Clean(modulePath)
			if modulePath == ".." || strings.HasPrefix(modulePath, "../") {
				continue
			}
		}
		entry := languagesByPath[modulePath]
		if entry == nil {
			entry = &moduleLanguages{}
			languagesByPath[modulePath] = entry
		}
		language := strings.TrimSpace(module.Language)
		if language == "" || strings.EqualFold(language, "Generic") || strings.EqualFold(language, "Unknown") {
			continue
		}
		if entry.language == "" {
			entry.language = language
		} else if entry.language != language {
			entry.conflict = true
		}
	}
	paths := make([]string, 0, len(languagesByPath))
	for modulePath := range languagesByPath {
		paths = append(paths, modulePath)
	}
	sort.Strings(paths)
	modules := make([]topologyModule, 0, len(paths))
	for _, modulePath := range paths {
		entry := languagesByPath[modulePath]
		language := entry.language
		if entry.conflict {
			language = ""
		}
		modules = append(modules, topologyModule{path: modulePath, language: language})
	}
	return modules
}

func formatModuleSection(modules []topologyModule, budget int) string {
	maxShown := len(modules)
	if maxShown > maxTopologyModules {
		maxShown = maxTopologyModules
	}
	var section strings.Builder
	section.WriteString("\n[MODULES]\n")
	shown := 0
	for shown < maxShown {
		module := modules[shown]
		line := module.path
		if module.language != "" {
			line += " (" + module.language + ")"
		}
		line += "\n"
		if budget > 0 && section.Len()+len(line) > budget {
			break
		}
		section.WriteString(line)
		shown++
	}
	if shown < len(modules) {
		if shown == 0 {
			return ""
		}
		section.WriteString(fmt.Sprintf("... [%d of %d modules shown]\n", shown, len(modules)))
	}
	return section.String()
}

func (f *Formatter) writeExternalContextSection(sb *strings.Builder, t *model.ProjectTopology) {
	if t == nil || len(t.ExternalContext) == 0 {
		return
	}
	sb.WriteString("\n[EXTERNAL CONTEXT]\n")
	for _, ctx := range t.ExternalContext {
		sb.WriteString(fmt.Sprintf("%s [read-only]\n", ctx.Path))
		if len(ctx.Top) == 0 {
			sb.WriteString("Top: none\n")
			continue
		}
		parts := make([]string, 0, len(ctx.Top))
		for _, item := range ctx.Top {
			name := item.Name
			if item.IsDir {
				name += "/"
			}
			parts = append(parts, name)
		}
		sb.WriteString(fmt.Sprintf("Top: %s\n", strings.Join(parts, ", ")))
	}
}

func (f *Formatter) writeTaggedFilesSection(sb *strings.Builder, taggedFiles []TaggedFile) {
	if len(taggedFiles) == 0 {
		return
	}
	sb.WriteString("\n[USER TAGGED FILES]\n")
	for _, tf := range taggedFiles {
		sb.WriteString(fmt.Sprintf("FILE:%s\n", tf.Path))
	}
}

func (f *Formatter) writeTopologySection(sb *strings.Builder, t *model.ProjectTopology, activeExtractions int) {
	sb.WriteString("[PROJECT TOPOLOGY]\n")
	if len(t.Languages) > 0 {
		sb.WriteString(fmt.Sprintf("Languages: %s\n", strings.Join(t.Languages, ", ")))
	}
	if shouldPrintPrimary(t) {
		sb.WriteString(fmt.Sprintf("Primary: %s\n", t.PrimaryLanguage))
	}
	if len(t.Stack) > 0 {
		sb.WriteString(fmt.Sprintf("Stack: %s\n", strings.Join(t.Stack, ", ")))
	}
	if t.Structure != "" && t.Structure != "Unknown" {
		sb.WriteString(fmt.Sprintf("Structure: %s\n", t.Structure))
	}
	if activeExtractions > 0 {
		sb.WriteString(fmt.Sprintf("Active Extractions: %d files\n", activeExtractions))
	}
}

// PackageOrigin identifies the module and source root contributing to a summary.
type PackageOrigin struct {
	ModuleIndex, RootIndex int
}

// TopologyPackages returns Schema A summaries and only their selected contributors.
func TopologyPackages(t *model.ProjectTopology) ([]model.Package, map[string][]PackageOrigin) {
	origins := make(map[string][]PackageOrigin)
	packages := selectTopologyPackages(t, true, origins)
	return packages, origins
}

func schemaATopologyPackages(t *model.ProjectTopology, includeHTML ...bool) []model.Package {
	return selectTopologyPackages(t, len(includeHTML) == 0 || includeHTML[0], nil)
}

func selectTopologyPackages(t *model.ProjectTopology, includeHTML bool, origins map[string][]PackageOrigin) []model.Package {
	type supplemental struct {
		pkg    model.Package
		origin PackageOrigin
	}
	var packages []model.Package
	var html []supplemental
	packageIndexes := make(map[string]int)

	for i, m := range t.Modules {
		roots := m.SourceRoots
		m.SourceRoots = nil
		for j, sr := range roots {
			origin := PackageOrigin{i, j}
			if sr.SupplementalHTML {
				if includeHTML {
					for _, pkg := range sr.Packages {
						html = append(html, supplemental{pkg, origin})
					}
				}
				continue
			}
			m.SourceRoots = append(m.SourceRoots, sr)
			if origins != nil {
				for _, pkg := range sr.Packages {
					origins[pkg.Path] = append(origins[pkg.Path], origin)
				}
			}
		}
		for _, pkg := range schemaAPackages(m) {
			idx, exists := packageIndexes[pkg.Path]
			if !exists {
				packageIndexes[pkg.Path] = len(packages)
				packages = append(packages, pkg)
				continue
			}
			packages[idx] = mergeSchemaAPackage(packages[idx], pkg)
		}
	}

	// Apply the supplemental cap before merging by package path.
	sort.Slice(html, func(i, j int) bool {
		entry := func(p model.Package) bool {
			for _, f := range p.TopFiles {
				if strings.EqualFold(f.Name, "index.html") || strings.EqualFold(f.Name, "index.htm") {
					return true
				}
			}
			return false
		}
		if entry(html[i].pkg) != entry(html[j].pkg) {
			return entry(html[i].pkg)
		}
		return html[i].pkg.Path < html[j].pkg.Path
	})
	if len(html) > 8 {
		html = html[:8]
	}
	for _, selected := range html {
		pkg := selected.pkg
		if origins != nil {
			origins[pkg.Path] = append(origins[pkg.Path], selected.origin)
		}
		if idx, exists := packageIndexes[pkg.Path]; exists {
			// Preserve existing source order and append HTML representatives.
			packages[idx].FileCount += pkg.FileCount
			packages[idx].TopFiles = append(packages[idx].TopFiles, pkg.TopFiles...)
		} else {
			packageIndexes[pkg.Path] = len(packages)
			packages = append(packages, pkg)
		}
	}
	return packages
}

func schemaAPackages(module model.Module) []model.Package {
	var packages []model.Package
	packageIndexes := make(map[string]int)

	for _, sourceRoot := range module.SourceRoots {
		for _, pkg := range sourceRoot.Packages {
			idx, exists := packageIndexes[pkg.Path]
			if !exists {
				packageIndexes[pkg.Path] = len(packages)
				packages = append(packages, model.Package{
					Name:      pkg.Name,
					Path:      pkg.Path,
					FileCount: pkg.FileCount,
					Heaviest:  pkg.Heaviest,
					TopFiles:  append([]model.FileSummary(nil), pkg.TopFiles...),
					AuxFiles:  append([]model.FileSummary(nil), pkg.AuxFiles...),
				})
				continue
			}
			packages[idx] = mergeSchemaAPackage(packages[idx], pkg)
		}
	}

	return packages
}

func mergeSchemaAPackage(left, right model.Package) model.Package {
	left.FileCount += right.FileCount
	for _, file := range right.TopFiles {
		left.TopFiles = addSchemaATopFile(left.TopFiles, file)
	}
	for _, file := range right.AuxFiles {
		left.AuxFiles = addSchemaAAuxFile(left.AuxFiles, file)
	}
	if len(left.TopFiles) > 0 {
		left.Heaviest = model.HeaviestFile{
			Name: left.TopFiles[0].Name,
			Path: left.TopFiles[0].Path,
			Size: left.TopFiles[0].Size,
			Kind: left.TopFiles[0].Kind,
		}
	}
	return left
}

func addSchemaATopFile(files []model.FileSummary, file model.FileSummary) []model.FileSummary {
	return addSchemaFile(files, file, sortByPriorityThenSizeDesc)
}

func addSchemaAAuxFile(files []model.FileSummary, file model.FileSummary) []model.FileSummary {
	return addSchemaFile(files, file, sortByKindThenSizeDesc)
}

// addSchemaFile adds file if not duplicate (by path), then sorts using the provided ordering function.
func addSchemaFile(files []model.FileSummary, file model.FileSummary, sortFn func([]model.FileSummary)) []model.FileSummary {
	for _, existing := range files {
		if existing.Path == file.Path {
			return files
		}
	}
	files = append(files, file)
	sortFn(files)
	return files
}

func sortByPriorityThenSizeDesc(files []model.FileSummary) {
	sort.SliceStable(files, func(i, j int) bool {
		pi := schemaATopFilePriority(files[i])
		pj := schemaATopFilePriority(files[j])
		if pi != pj {
			return pi > pj
		}
		if files[i].Size == files[j].Size {
			return files[i].Path < files[j].Path
		}
		return files[i].Size > files[j].Size
	})
}

func sortByKindThenSizeDesc(files []model.FileSummary) {
	sort.SliceStable(files, func(i, j int) bool {
		if schemaAAuxFileKindRank(files[i].Kind) != schemaAAuxFileKindRank(files[j].Kind) {
			return schemaAAuxFileKindRank(files[i].Kind) < schemaAAuxFileKindRank(files[j].Kind)
		}
		if files[i].Size == files[j].Size {
			return files[i].Path < files[j].Path
		}
		return files[i].Size > files[j].Size
	})
}

func schemaAAuxFileKindRank(kind string) int {
	switch kind {
	case model.FileKindBinary:
		return 0
	case model.FileKindAsset:
		return 1
	default:
		return 2
	}
}

func schemaATopFilePriority(file model.FileSummary) int {
	lowerPath := strings.ToLower(file.Path)
	base := strings.ToLower(filepath.Base(file.Path))
	ext := strings.ToLower(filepath.Ext(base))

	if isSchemaACriticalGuidanceDoc(base) {
		return 100
	}
	if isSchemaAIdentityManifest(base) {
		return 98
	}
	if isSchemaAOperationalConfigFile(base) {
		return 95
	}
	if priority := schemaAHighSignalDocPriority(lowerPath, base); priority > 0 {
		return priority
	}
	if isSchemaARootStaticSiteEntryPath(lowerPath, base) {
		return 82
	}
	if isRootWebResourceName(base) {
		return 80
	}
	if isKnownStaticWebPath(lowerPath) {
		return 80
	}
	if ext == ".sh" || ext == ".bash" || ext == ".zsh" {
		return 70
	}
	if file.Kind == model.FileKindAsset {
		return 35
	}
	if file.Kind == model.FileKindBinary {
		return 30
	}
	return 60
}

func isSchemaACriticalGuidanceDoc(base string) bool {
	return filegroups.IsCriticalGuidanceDoc(base)
}

func isSchemaAIdentityManifest(base string) bool {
	return filegroups.IsIdentityManifest(base)
}

func isSchemaAOperationalConfigFile(base string) bool {
	return filegroups.IsOperationalConfigFile(base)
}

func isSchemaARootStaticSiteEntryPath(lowerPath, base string) bool {
	return filegroups.IsRootStaticSiteEntryPath(lowerPath, base)
}

func schemaAHighSignalDocPriority(lowerPath, base string) int {
	if filepath.Ext(base) != ".md" {
		return 0
	}
	if strings.Contains(lowerPath, "archive"+string(filepath.Separator)) ||
		strings.HasSuffix(lowerPath, "archive") {
		return 0
	}
	if !isShallowDocumentationPath(lowerPath) {
		return 0
	}
	if isArchitectureLikeDoc(base) {
		return 92
	}
	if isPlanningArtifactDoc(base) {
		return 85
	}
	return 90
}

func formatPackageLine(pkg model.Package) string {
	top := formatTopFiles(pkg.Path, pkg.TopFiles, pkg.Heaviest)
	hasTop := top != "none"
	hasAux := len(pkg.AuxFiles) > 0
	if !hasTop && !hasAux {
		return ""
	}

	line := fmt.Sprintf("Pkg: %s [%d files] -> ", displayPackagePath(pkg.Path), pkg.FileCount)
	if hasTop {
		line += fmt.Sprintf("Top: %s", top)
	}
	if hasAux {
		if hasTop {
			line += "; "
		}
		line += fmt.Sprintf("Aux: %s", formatFileList(pkg.Path, pkg.AuxFiles))
	}
	return line
}

// GenerateSchemaB builds the context prompt with extracted code.
func (f *Formatter) GenerateSchemaB(t *model.ProjectTopology, extractions []ExtractionResult, query string) (string, []ExtractionMetadata) {
	instr := f.currentInstructions()
	constraint := fmt.Sprintf(instr.SchemaBConstraint, query)
	return f.generateExtractedContext(extractions, func(items []ExtractionResult, metadata []ExtractionMetadata) string {
		return f.buildSchemaBBody(t, items, metadata, constraint)
	})
}

// generateExtractedContext applies the same per-file trimming and total byte
// target to code context and supplemental review context. Fixed framing stays
// intact even when it alone exceeds the target.
func (f *Formatter) generateExtractedContext(extractions []ExtractionResult, build func([]ExtractionResult, []ExtractionMetadata) string) (string, []ExtractionMetadata) {
	var metadata []ExtractionMetadata
	processed := make([]ExtractionResult, 0, len(extractions))
	for _, extraction := range extractions {
		meta := ExtractionMetadata{Path: extraction.Path, OriginalSize: len(extraction.Content)}
		content := extraction.Content
		if f.MaxContextFileBytes > 0 && len(content) > f.MaxContextFileBytes {
			content = f.trimContent(content, f.MaxContextFileBytes)
			meta.Truncated = true
		}
		processed = append(processed, ExtractionResult{Path: extraction.Path, Content: content, FullFile: extraction.FullFile})
		metadata = append(metadata, meta)
	}
	for {
		body := build(processed, metadata)
		if f.MaxPromptTwoBytes <= 0 || len(body) <= f.MaxPromptTwoBytes || len(processed) == 0 {
			return body, metadata
		}
		last := len(processed) - 1
		metadata[last].Dropped = true
		processed = processed[:last]
	}
}

// GenerateReviewContinuation renders only supplemental context for an
// existing review conversation. It intentionally omits topology, task text,
// changed-file blocks, and the initial diff.
func (f *Formatter) GenerateReviewContinuation(extractions []ExtractionResult, repositoryMarker string) (string, []ExtractionMetadata) {
	const framing = "[REVIEW CONTINUATION]\nSupplemental repository context requested for the existing review follows.\nThese files reflect the filesystem at continuation time and may be newer than the initial review context.\nContinue the existing review and report findings, risks, or a clear no-issues result. Do not request more FILE:, PREFIX:, or NEAR: selectors in this response.\n\n"
	return f.generateExtractedContext(extractions, func(items []ExtractionResult, metadata []ExtractionMetadata) string {
		var sb strings.Builder
		sb.WriteString(framing)
		sb.WriteString(repositoryMarker)
		sb.WriteString("[CONTEXT]\n")
		for i, extraction := range items {
			label := "Extracted Span"
			if strings.HasPrefix(extraction.Content, "Binary file: ") {
				label = "Binary Summary"
			} else if extraction.FullFile {
				label = "Full File"
			}
			if metadata[i].Truncated {
				label += ", Truncated"
			}
			fmt.Fprintf(&sb, "--- File: %s (%s) ---\n%s\n--- End File ---\n", extraction.Path, label, extraction.Content)
		}
		return sb.String()
	})
}

func (f *Formatter) buildSchemaBBody(t *model.ProjectTopology, extractions []ExtractionResult, metadata []ExtractionMetadata, constraint string) string {
	var sb strings.Builder
	f.writeTopologySection(&sb, t, len(extractions))

	sb.WriteString(constraint)
	sb.WriteString("\n[CONTEXT]\n")
	for i, e := range extractions {
		label := "Extracted Span"
		if strings.HasPrefix(e.Content, "Binary file: ") {
			label = "Binary Summary"
		} else if e.FullFile {
			label = "Full File"
		}
		truncated := i < len(metadata) && metadata[i].Truncated
		if truncated {
			label += ", Truncated"
		}
		sb.WriteString(fmt.Sprintf("--- File: %s (%s) ---\n", e.Path, label))
		sb.WriteString(e.Content)
		if truncated {
			sb.WriteString("\n--- End File (TRUNCATED) ---\n")
		} else {
			sb.WriteString("\n--- End File ---\n")
		}
	}

	return sb.String()
}

func shouldPrintPrimary(t *model.ProjectTopology) bool {
	return len(t.Languages) > 1 && t.PrimaryLanguage != "" && t.PrimaryLanguage != "Unknown"
}

func (f *Formatter) trimContent(content string, limit int) string {
	if limit <= 0 || len(content) <= limit {
		return content
	}

	half := limit / 2
	start := content[:half]
	// Use DecodeLastRuneInString to find safe boundary backward
	for len(start) > 0 {
		r, size := utf8.DecodeLastRuneInString(start)
		if r != utf8.RuneError || size > 1 {
			break
		}
		start = start[:len(start)-1]
	}

	end := content[len(content)-half:]
	// Use DecodeRuneInString to find safe boundary forward
	for len(end) > 0 {
		r, size := utf8.DecodeRuneInString(end)
		if r != utf8.RuneError || size > 1 {
			break
		}
		end = end[size:]
	}

	truncatedBytes := len(content) - len(start) - len(end)
	return fmt.Sprintf("%s\n... [Truncated %d bytes] ...\n%s", start, truncatedBytes, end)
}

func (f *Formatter) currentInstructions() PromptInstructions {
	if f == nil {
		return DefaultInstructions
	}
	expected := InstructionsForFocus(f.Focus)
	if f.customInstructions || f.Instructions != expected {
		if f.Instructions != (PromptInstructions{}) {
			return f.Instructions
		}
	}
	if expected == (PromptInstructions{}) {
		return f.Instructions
	}
	return expected
}

// ExtractionResult stores the result of a single extraction command.
type ExtractionResult struct {
	Path     string
	Content  string
	FullFile bool
}

// ExtractionMetadata tracks trimming status for the TUI and sidecars.
type ExtractionMetadata struct {
	Path         string
	OriginalSize int
	Truncated    bool // Per-file truncation happened
	Dropped      bool // File was dropped entirely due to total limit
}

func formatTopFiles(packagePath string, files []model.FileSummary, heaviest model.HeaviestFile) string {
	if len(files) == 0 && heaviest.Name != "" {
		files = []model.FileSummary{{
			Name: heaviest.Name,
			Path: heaviest.Path,
			Size: heaviest.Size,
		}}
	}
	if len(files) == 0 {
		return "none"
	}

	return formatFileList(packagePath, files)
}

func formatFileList(packagePath string, files []model.FileSummary) string {
	parts := make([]string, 0, len(files))
	for _, file := range files {
		name := displayPathRelativeToPackage(packagePath, file)
		parts = append(parts, formatFileSummary(name, file))
	}
	return strings.Join(parts, ", ")
}

func formatFileSummary(name string, file model.FileSummary) string {
	if file.Kind == model.FileKindAsset || file.Kind == model.FileKindBinary {
		return fmt.Sprintf("%s (%s, %s)", name, FormatFileSize(file.Size), file.Kind)
	}
	return fmt.Sprintf("%s (%s)", name, FormatFileSize(file.Size))
}

func FormatFileSize(size int64) string {
	if size < 1024 {
		return fmt.Sprintf("%dB", size)
	}
	return fmt.Sprintf("%dKB", size/1024)
}

func displayPackagePath(path string) string {
	if path == "" {
		return "."
	}
	return path
}

func displayPathRelativeToPackage(packagePath string, file model.FileSummary) string {
	if file.Path == "" {
		return file.Name
	}
	if packagePath == "" {
		return file.Path
	}

	rel, err := filepath.Rel(packagePath, file.Path)
	if err == nil && rel != "." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && rel != ".." {
		return rel
	}
	if file.Name != "" {
		return file.Name
	}
	return file.Path
}
