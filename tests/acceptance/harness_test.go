package acceptance

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestMain baut heddle (und heddlew unter Windows) sowie den Stub einmal und
// richtet eine eigene Git-Konfiguration ein.
func TestMain(m *testing.M) {
	root, err := moduleRoot()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	buildDir, err := os.MkdirTemp("", "heddle-acceptance-bin-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	code := 1
	defer func() {
		removeTree(buildDir)
		if TemplateRepo != "" {
			removeTree(TemplateRepo)
		}
		os.Exit(code)
	}()

	if RealGit, err = exec.LookPath("git"); err != nil {
		fmt.Fprintln(os.Stderr, "git fehlt:", err)
		return
	}

	gitConfig, err := isolateGit(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return
	}
	defer os.Remove(gitConfig.Dir)
	environ := append(os.Environ(),
		"GIT_CONFIG_GLOBAL="+gitConfig.Path,
		"GIT_CONFIG_NOSYSTEM=1",
		"HEDDLE_TEST_GUARD=1",
	)
	for _, entry := range environ {
		key, value, found := strings.Cut(entry, "=")
		if found {
			_ = os.Setenv(key, value)
		}
	}

	exe := ""
	if isWindows {
		exe = ".exe"
	}
	HeddleBin = filepath.Join(buildDir, "heddle"+exe)
	StubBin = filepath.Join(buildDir, "stub"+exe)
	if err := build(root, HeddleBin, "./cmd/heddle"); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return
	}
	if err := build(root, StubBin, "./tests/acceptance/stub"); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return
	}
	if isWindows {
		HeddlewBin = filepath.Join(buildDir, "heddlew.exe")
		if err := buildFlags(root, HeddlewBin, "-H=windowsgui", "./cmd/heddlew"); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return
		}
	}
	// Dieselbe Langform, die heddle selbst über os.Executable meldet.
	for _, path := range []*string{&HeddleBin, &StubBin, &HeddlewBin} {
		if *path == "" {
			continue
		}
		if resolved, err := filepath.EvalSymlinks(*path); err == nil {
			*path = resolved
		}
	}

	TemplateRepo, err = makeTemplateRepo()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return
	}

	code = m.Run()
}

func moduleRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if Exists(filepath.Join(dir, "go.mod")) {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("go.mod nicht gefunden")
		}
		dir = parent
	}
}

func build(root, output, pkg string) error {
	return buildFlags(root, output, "", pkg)
}

func buildFlags(root, output, flag, pkg string) error {
	args := []string{"build"}
	if flag != "" {
		args = append(args, "-ldflags="+flag)
	}
	args = append(args, "-o", output, pkg)
	cmd := exec.Command("go", args...)
	cmd.Dir = root
	cmd.Env = os.Environ()
	outputText, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("go %s: %v\n%s", strings.Join(args, " "), err, outputText)
	}
	return nil
}

type gitIsolation struct {
	Dir  string
	Path string
}

func isolateGit(root string) (gitIsolation, error) {
	dir, err := os.MkdirTemp("", "fabtest-gitconfig-")
	if err != nil {
		return gitIsolation{}, err
	}
	path := filepath.Join(dir, "gitconfig")
	text := "[core]\n\tautocrlf = false\n\teol = lf\n" +
		"[init]\n\tdefaultBranch = main\n" +
		"[user]\n\tname = Test\n\temail = test@example.com\n" +
		"[maintenance]\n\tauto = false\n"
	if err := os.WriteFile(path, []byte(text), 0o666); err != nil {
		os.RemoveAll(dir)
		return gitIsolation{}, err
	}
	return gitIsolation{Dir: dir, Path: path}, nil
}

func runGit(dir string, args ...string) error {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = os.Environ()
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("git %s: %v\n%s", strings.Join(args, " "), err, output)
	}
	return nil
}

func makeTemplateRepo() (string, error) {
	path, err := os.MkdirTemp("", "fabtest-git-")
	if err != nil {
		return "", err
	}
	steps := [][]string{
		{"init", "-q", "-b", "main"},
		{"config", "user.email", "test@example.com"},
		{"config", "user.name", "Test"},
		{"config", "maintenance.auto", "false"},
		{"config", "gc.auto", "0"},
	}
	for _, step := range steps {
		if err := runGit(path, step...); err != nil {
			os.RemoveAll(path)
			return "", err
		}
	}
	if err := os.WriteFile(filepath.Join(path, "README.md"), []byte("start\n"), 0o666); err != nil {
		return "", err
	}
	for _, step := range [][]string{{"add", "README.md"}, {"commit", "-qm", "start"}} {
		if err := runGit(path, step...); err != nil {
			os.RemoveAll(path)
			return "", err
		}
	}
	return path, nil
}
