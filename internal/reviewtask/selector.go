package reviewtask

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var commitHash = regexp.MustCompile("^[0-9a-fA-F]{7,}$")
var firstParentOffset = regexp.MustCompile("^~[0-9]+$")

// IsCountCandidate lets the CLI route numeric arguments through selector
// validation before treating a leading dash as an option.
func IsCountCandidate(arg string) bool {
	return len(arg) > 1 && arg[0] == '-' && arg[1] >= '0' && arg[1] <= '9'
}

// ParseSelector consumes the first review argument only if it selects commits.
// ModeDefault leaves the argument in the user's guidance.
func ParseSelector(arg string) (Mode, string, error) {
	switch {
	case strings.ContainsAny(arg, " \t\r\n"):
		return ModeDefault, "", nil
	case commitHash.MatchString(arg):
		return ModeCommit, arg, nil
	case arg == ".." || strings.HasPrefix(arg, "../") || strings.HasPrefix(arg, `..\`) || strings.HasSuffix(arg, "..."):
		return ModeDefault, "", nil
	case strings.Contains(arg, ".."):
		if err := ValidateSource(ModeRange, arg); err != nil {
			return ModeDefault, "", err
		}
		return ModeRange, arg, nil
	case firstParentOffset.MatchString(arg):
		return ModeDefault, "", fmt.Errorf("use -%s instead of %s to review recent commits", arg[1:], arg)
	case IsCountCandidate(arg):
		n, err := strconv.ParseUint(arg[1:], 10, 31)
		if err != nil || n == 0 {
			return ModeDefault, "", fmt.Errorf("invalid commit count %q: expected -N with a positive integer", arg)
		}
		return ModeRange, fmt.Sprintf("HEAD~%d..HEAD", n), nil
	}
	return ModeDefault, "", nil
}

func validEndpoint(ref string) bool {
	return ref != "" && !strings.HasPrefix(ref, "-") && !strings.ContainsAny(ref, " \t\r\n\x00") && !strings.Contains(ref, "..")
}

func resolveCommit(root, ref string) (string, error) {
	// Git may warn on stderr even when it resolves a symbolic ref successfully.
	cmd := exec.Command("git", "rev-parse", "--verify", "--end-of-options", ref+"^{commit}")
	cmd.Dir = root
	out, err := cmd.Output()
	id := strings.TrimSpace(string(out))
	if err != nil || !commitHash.MatchString(id) || (len(id) != 40 && len(id) != 64) || (commitHash.MatchString(ref) && !strings.HasPrefix(id, strings.ToLower(ref))) {
		return "", fmt.Errorf("cannot resolve %q to a unique commit (check the ref and available history)", ref)
	}
	return id, nil
}

func (set ChangeSet) scope() string {
	switch set.Mode {
	case ModeCommit:
		return "Commit " + set.Ref
	case ModeRange:
		a, b, _ := strings.Cut(set.Ref, "..")
		if count, ok := strings.CutPrefix(a, "HEAD"); ok && b == "HEAD" && firstParentOffset.MatchString(count) {
			unit := "commits"
			if count == "~1" {
				unit = "commit"
			}
			return fmt.Sprintf("Cumulative diff of the last %s %s (%s)", count[1:], unit, set.Ref)
		}
		return "Cumulative diff between " + a + " and " + b
	}
	return ""
}

// Inspect the exact tree entry first so symlinks, gitlinks and oversized
// blobs never enter the optional complete-file reader.
func committedFileReader(root, commit string) stableFileReader {
	return func(path string, limit int) ([]byte, stableFileOutcome) {
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil, stableFileUnavailable
		}
		entry, err := runGit(root, "--literal-pathspecs", "ls-tree", "-l", "-z", commit, "--", filepath.ToSlash(rel))
		header, _, ok := strings.Cut(entry, "\t")
		fields := strings.Fields(header)
		if err != nil || !ok || len(fields) != 4 || !strings.HasPrefix(fields[0], "100") || fields[1] != "blob" {
			return nil, stableFileUnavailable
		}
		size, err := strconv.ParseInt(fields[3], 10, 64)
		if err != nil {
			return nil, stableFileUnavailable
		}
		if size > int64(limit) {
			return nil, stableFileOversized
		}
		content, err := runGit(root, "cat-file", "blob", fields[2])
		if err != nil || int64(len(content)) != size {
			return nil, stableFileUnavailable
		}
		return []byte(content), stableFileOK
	}
}
