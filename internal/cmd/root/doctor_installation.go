package root

import (
	"debug/buildinfo"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
)

const (
	cliMainPackage = "github.com/Life-USTC/CLI/cmd/life-ustc"
	coreModulePath = "github.com/Life-USTC/client-core"
)

type installationStatus struct {
	Executable         string           `json:"executable,omitempty"`
	ResolvedExecutable string           `json:"resolvedExecutable,omitempty"`
	PATHExecutable     string           `json:"pathExecutable,omitempty"`
	Build              executableBuild  `json:"build"`
	Copies             []pathExecutable `json:"copies"`
	PathConflict       bool             `json:"pathConflict"`
}

type executableBuild struct {
	Version            string `json:"version,omitempty"`
	Revision           string `json:"revision,omitempty"`
	Dirty              bool   `json:"dirty"`
	ClientCoreVersion  string `json:"clientCoreVersion,omitempty"`
	ClientCoreReplaced bool   `json:"clientCoreReplaced,omitempty"`
}

type pathExecutable struct {
	Path         string           `json:"path"`
	Alternatives []string         `json:"alternatives,omitempty"`
	Current      bool             `json:"current"`
	Build        *executableBuild `json:"build,omitempty"`
}

func describeInstallation(current string, path []string, info *debug.BuildInfo, usedVersion string) installationStatus {
	out := installationStatus{
		Executable: current,
		Build:      describeBuild(info, usedVersion),
		Copies:     []pathExecutable{},
	}
	if current != "" {
		out.ResolvedExecutable, _ = filepath.EvalSymlinks(current)
	}
	currentFile, _ := os.Stat(current)
	var files []os.FileInfo
	seen := make(map[string]bool)
	names := executableNames()
	for _, dir := range path {
		for _, name := range names {
			file, err := filepath.Abs(filepath.Join(dir, name))
			if err != nil || seen[file] {
				continue
			}
			seen[file] = true
			fi, err := os.Stat(file)
			if err != nil || !fi.Mode().IsRegular() || (runtime.GOOS != "windows" && fi.Mode().Perm()&0111 == 0) {
				continue
			}
			if out.PATHExecutable == "" {
				out.PATHExecutable = file
			}
			i := sameFileIndex(files, fi)
			if i >= 0 {
				out.Copies[i].Alternatives = append(out.Copies[i].Alternatives, file)
				continue
			}
			files = append(files, fi)
			entry := pathExecutable{Path: file, Current: currentFile != nil && os.SameFile(currentFile, fi)}
			if entry.Current {
				entry.Build = &out.Build
			} else if installed, err := buildinfo.ReadFile(file); err == nil && installed.Path == cliMainPackage {
				build := describeBuild(installed, developmentVersion(installed))
				entry.Build = &build
			}
			out.Copies = append(out.Copies, entry)
		}
	}
	out.PathConflict = len(out.Copies) > 1 || (currentFile != nil && len(out.Copies) > 0 && !out.Copies[0].Current)
	return out
}

func executableNames() []string {
	if runtime.GOOS != "windows" {
		return []string{"life-ustc"}
	}
	extensions := filepath.SplitList(os.Getenv("PATHEXT"))
	if len(extensions) == 0 {
		extensions = []string{".COM", ".EXE", ".BAT", ".CMD"}
	}
	names := make([]string, 0, len(extensions))
	for _, ext := range extensions {
		if strings.HasPrefix(ext, ".") && !strings.ContainsAny(ext, `/\`) {
			names = append(names, "life-ustc"+ext)
		}
	}
	return names
}

func sameFileIndex(known []os.FileInfo, file os.FileInfo) int {
	for i, candidate := range known {
		if os.SameFile(candidate, file) {
			return i
		}
	}
	return -1
}

func describeBuild(info *debug.BuildInfo, usedVersion string) executableBuild {
	out := executableBuild{Version: usedVersion}
	out.Revision, out.Dirty, _ = buildRevision(info)
	if info == nil {
		return out
	}
	for _, dependency := range info.Deps {
		if dependency.Path == coreModulePath {
			out.ClientCoreVersion = dependency.Version
			if dependency.Replace != nil {
				out.ClientCoreReplaced = true
				out.ClientCoreVersion = dependency.Replace.Version
				if out.ClientCoreVersion == "" {
					out.ClientCoreVersion = "(local)"
				}
			}
			break
		}
	}
	return out
}

type completionStatus struct {
	Shell   string `json:"shell"`
	State   string `json:"state"`
	Script  string `json:"script,omitempty"`
	Profile string `json:"profile,omitempty"`
}

func describeCompletions() []completionStatus {
	var entries []completionStatus
	for _, shell := range []string{"bash", "zsh", "fish", "powershell"} {
		entry := completionStatus{Shell: shell, State: "not_detected"}
		plan, err := planCompletionInstall(shell, false)
		if err != nil {
			entries = append(entries, entry)
			continue
		}
		entries = append(entries, detectCompletion(entry, plan))
	}
	return entries
}

func detectCompletion(entry completionStatus, plan completionInstall) completionStatus {
	localScript := isRegularFile(plan.scriptPath)
	systemScript := isRegularFile(plan.systemPath)
	if localScript {
		entry.State, entry.Script = "script_found", plan.scriptPath
	}
	if !localScript && systemScript {
		entry.State, entry.Script = "system_script_found", plan.systemPath
	}
	if plan.rcPath == "" {
		return entry
	}
	profile := profileScript(plan.rcPath)
	hasBlock := strings.Contains(profile, completionBlockStart) && strings.Contains(profile, completionBlockEnd)
	if hasBlock {
		entry.Profile = plan.rcPath
		if localScript {
			entry.State = "profile_hook_found"
		} else {
			entry.State = "script_missing"
		}
		return entry
	}
	for line := range strings.SplitSeq(profile, "\n") {
		if isManualLoader(line, plan.scriptPath) {
			entry.State, entry.Profile = "profile_hook_found", plan.rcPath
			break
		}
	}
	return entry
}

func isRegularFile(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.Mode().IsRegular()
}

func profileScript(path string) string {
	if !isRegularFile(path) {
		return ""
	}
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, 512<<10))
	if err != nil {
		return ""
	}
	return string(data)
}
