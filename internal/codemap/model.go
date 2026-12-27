package codemap

import "github.com/PVRLabs/aibadger/internal/model"

// Only repository-relative data belongs in the portable report.
type reportTopology struct {
	Languages []string        `json:"languages"`
	Primary   string          `json:"primary"`
	Stack     []string        `json:"stack"`
	Structure string          `json:"structure"`
	Packages  []reportPackage `json:"packages"`
}

type reportPackage struct {
	Path      string              `json:"path"`
	FileCount int                 `json:"file_count"`
	TopFiles  []model.FileSummary `json:"top_files,omitempty"`
	AuxFiles  []model.FileSummary `json:"aux_files,omitempty"`
	Origins   []packageOrigin     `json:"origins"`
}

type packageOrigin struct {
	ModuleIndex int    `json:"module_index"`
	Module      string `json:"module"`
	Language    string `json:"language,omitempty"`
	Root        string `json:"root"`
	Role        string `json:"role,omitempty"`
}

type languageStats struct {
	Lines int `json:"lines"`
	Files int `json:"files"`
}

type sourceFile struct {
	Name  string `json:"name"`
	Lines int    `json:"lines"`
}

// directory contains metadata only. Children omit zero-line geometry after
// recursive accounting; DirectByLang must never be inferred from Children.
type directory struct {
	Topology         *reportTopology          `json:"topology,omitempty"`
	GeneratorVersion string                   `json:"generatorVersion,omitempty"`
	Reproduction     *reproduction            `json:"reproduction,omitempty"`
	Name             string                   `json:"name"`
	Path             string                   `json:"path"`
	Lines            int                      `json:"lines"`
	Files            int                      `json:"files"`
	DirectLines      int                      `json:"directLines"`
	FileList         []sourceFile             `json:"fileList"`
	DirectFiles      int                      `json:"directFiles"`
	Languages        map[string]languageStats `json:"languages"`
	DirectByLang     map[string]languageStats `json:"directLanguages"`
	Children         []*directory             `json:"children"`
}
