package main_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// setupGitProject turns the test project into a registered git repository with one commit on main.
func setupGitProject(t *testing.T, env *TestEnv) {
	t.Helper()
	runGit(t, env.ProjectDir, "init", "-q", "-b", "main")
	runGit(t, env.ProjectDir, "add", "-A")
	runGit(t, env.ProjectDir, "commit", "-q", "-m", "init")
	_, err := env.runCLI(t, "register", "--project", env.ProjectDir)
	require.NoError(t, err)
}

func gitHead(t *testing.T, dir string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
	require.NoError(t, err)
	return strings.TrimSpace(string(out))
}

func writeProjectFile(t *testing.T, env *TestEnv, path, content string) {
	t.Helper()
	full := filepath.Join(env.ProjectDir, path)
	require.NoError(t, os.MkdirAll(filepath.Dir(full), 0755))
	require.NoError(t, os.WriteFile(full, []byte(content), 0644))
}

func commitAll(t *testing.T, env *TestEnv, msg string) {
	t.Helper()
	runGit(t, env.ProjectDir, "add", "-A")
	runGit(t, env.ProjectDir, "commit", "-q", "-m", msg)
}

// getCompare fetches the compare page for the test project with the given query string.
func getCompare(t *testing.T, env *TestEnv, query string) (int, string) {
	t.Helper()
	u := env.BaseURL + "/compare" + env.ProjectDir
	if query != "" {
		u += "?" + query
	}
	resp, err := http.Get(u)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, string(body)
}

// bootstrapValue extracts the JSON assigned to a bootstrap constant on the compare page.
func bootstrapValue(t *testing.T, body, name string) string {
	t.Helper()
	prefix := "const " + name + " = "
	start := strings.Index(body, prefix)
	require.GreaterOrEqual(t, start, 0, "bootstrap %s not found", name)
	rest := body[start+len(prefix):]
	return rest[:strings.Index(rest, ";\n")]
}

type placement struct {
	File  string `json:"file"`
	Line  int    `json:"line"`
	Where string `json:"where"`
}

func placementsOf(t *testing.T, body string) map[string]placement {
	t.Helper()
	var p map[string]placement
	require.NoError(t, json.Unmarshal([]byte(bootstrapValue(t, body, "placements")), &p))
	return p
}

func createComment(t *testing.T, env *TestEnv, file string, line int) int {
	t.Helper()
	resp := env.postJSON(t, "/api/comments", map[string]interface{}{
		"project_directory": env.ProjectDir,
		"file_path":         file,
		"line_start":        line,
		"line_end":          line,
		"selected_text":     "text",
		"comment_text":      "a comment",
	})
	defer func() { _ = resp.Body.Close() }()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var c struct {
		ID int `json:"id"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&c))
	return c.ID
}

func TestE2E_Compare_Uncommitted(t *testing.T) {
	env := setupE2E(t)
	setupGitProject(t, env)
	writeProjectFile(t, env, "test.md", "# Changed Document\n")
	writeProjectFile(t, env, "x.go", "package x\n")

	status, body := getCompare(t, env, "mode=uncommitted")
	require.Equal(t, http.StatusOK, status)
	assert.Contains(t, body, `data-path="test.md"`)
	assert.Contains(t, body, `data-path="x.go"`)
	assert.NotContains(t, body, `data-path="simple.md"`)
	assert.Contains(t, body, "diff-change")
	assert.Contains(t, body, "Changed Document")
	assert.Contains(t, body, `class="diff-status diff-status-added"`)
	assert.Contains(t, body, `class="diff-status diff-status-modified"`)
	assert.Equal(t, `"uncommitted"`, bootstrapValue(t, body, "compareMode"))
}

func TestE2E_Compare_SinceBase(t *testing.T) {
	env := setupE2E(t)
	setupGitProject(t, env)
	runGit(t, env.ProjectDir, "checkout", "-q", "-b", "feat")
	writeProjectFile(t, env, "feature.go", "package feature\n")
	commitAll(t, env, "feature")
	runGit(t, env.ProjectDir, "checkout", "-q", "main")
	writeProjectFile(t, env, "mainonly.go", "package mainonly\n")
	commitAll(t, env, "main moves on")
	runGit(t, env.ProjectDir, "checkout", "-q", "feat")
	writeProjectFile(t, env, "simple.md", "# Simple, edited\n")

	status, body := getCompare(t, env, "mode=base&base=main")
	require.Equal(t, http.StatusOK, status)
	assert.Contains(t, body, `data-path="feature.go"`)
	assert.Contains(t, body, `data-path="simple.md"`)
	assert.NotContains(t, body, `data-path="mainonly.go"`)
}

func TestE2E_Compare_Commit(t *testing.T) {
	env := setupE2E(t)
	setupGitProject(t, env)
	writeProjectFile(t, env, "one.go", "package one\n")
	commitAll(t, env, "one")
	sha := gitHead(t, env.ProjectDir)
	writeProjectFile(t, env, "two.go", "package two\n")
	commitAll(t, env, "two")

	status, body := getCompare(t, env, "mode=commit&commit="+sha)
	require.Equal(t, http.StatusOK, status)
	assert.Contains(t, body, `data-path="one.go"`)
	assert.NotContains(t, body, `data-path="two.go"`)
	assert.Equal(t, "true", bootstrapValue(t, body, "readOnly"))
}

func TestE2E_Compare_SinceCommit(t *testing.T) {
	env := setupE2E(t)
	setupGitProject(t, env)
	writeProjectFile(t, env, "one.go", "package one\n")
	commitAll(t, env, "one")
	sha := gitHead(t, env.ProjectDir)
	writeProjectFile(t, env, "two.go", "package two\n")
	commitAll(t, env, "two")
	writeProjectFile(t, env, "three.go", "package three\n")

	status, body := getCompare(t, env, "mode=since&commit="+sha)
	require.Equal(t, http.StatusOK, status)
	assert.NotContains(t, body, `data-path="one.go"`)
	assert.Contains(t, body, `data-path="two.go"`)
	assert.Contains(t, body, `data-path="three.go"`)
	assert.Equal(t, `"since"`, bootstrapValue(t, body, "compareMode"))
	assert.Equal(t, "false", bootstrapValue(t, body, "readOnly"))
	assert.Contains(t, body, `<option value="`+sha+`" selected`)

	commentID := createComment(t, env, "two.go", 1)
	_, body = getCompare(t, env, "mode=since&commit="+sha)
	assert.Equal(t, "line", placementsOf(t, body)[fmt.Sprint(commentID)].Where)
}

func TestE2E_Compare_SinceCommitLinkDefaultsToParentOfHead(t *testing.T) {
	env := setupE2E(t)
	setupGitProject(t, env)
	writeProjectFile(t, env, "one.go", "package one\n")
	commitAll(t, env, "one")
	parent := gitHead(t, env.ProjectDir)
	writeProjectFile(t, env, "two.go", "package two\n")
	commitAll(t, env, "two")

	_, body := getCompare(t, env, "mode=uncommitted")
	assert.Contains(t, body, `href="?mode=since&commit=`+parent+`"`)
}

func TestE2E_Compare_DefaultMode(t *testing.T) {
	env := setupE2E(t)
	setupGitProject(t, env)
	runGit(t, env.ProjectDir, "checkout", "-q", "-b", "feat")
	writeProjectFile(t, env, "feature.go", "package feature\n")
	commitAll(t, env, "feature")

	status, body := getCompare(t, env, "")
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, `"base"`, bootstrapValue(t, body, "compareMode"))
	assert.Contains(t, body, `data-path="feature.go"`)
}

func TestE2E_Compare_InvalidQuery(t *testing.T) {
	env := setupE2E(t)
	setupGitProject(t, env)
	outFile := filepath.Join(env.TempDir, "x")

	for _, query := range []string{
		"mode=bogus",
		"mode=base&base=nope",
		"mode=base&base=" + url.QueryEscape("../../etc"),
		"mode=commit&commit=" + url.QueryEscape("--output="+outFile),
		"mode=since&commit=" + url.QueryEscape("--output="+outFile),
		"mode=since&commit=deadbeef",
	} {
		status, _ := getCompare(t, env, query)
		assert.Equal(t, http.StatusBadRequest, status, query)
	}
	assert.NoFileExists(t, outFile)
}

func TestE2E_Compare_NotGitRepo(t *testing.T) {
	env := setupE2E(t)
	_, err := env.runCLI(t, "register", "--project", env.ProjectDir)
	require.NoError(t, err)

	status, body := getCompare(t, env, "")
	assert.Equal(t, http.StatusOK, status)
	assert.Contains(t, body, "not a git repository")

	resp, err := http.Get(fmt.Sprintf("%s/projects%s/", env.BaseURL, env.ProjectDir))
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	listing, _ := io.ReadAll(resp.Body)
	assert.NotContains(t, string(listing), "changes-link")
}

func TestE2E_Compare_UnregisteredPath(t *testing.T) {
	env := setupE2E(t)

	status, _ := getCompare(t, env, "")
	assert.Equal(t, http.StatusNotFound, status)
}

func TestE2E_Compare_NoChanges(t *testing.T) {
	env := setupE2E(t)
	setupGitProject(t, env)

	status, body := getCompare(t, env, "mode=uncommitted")
	assert.Equal(t, http.StatusOK, status)
	assert.Contains(t, body, "No changes")
}

func TestE2E_Compare_CommentPlacement(t *testing.T) {
	env := setupE2E(t)
	writeProjectFile(t, env, "gone.go", "package gone\n")
	setupGitProject(t, env)
	require.NoError(t, os.Remove(filepath.Join(env.ProjectDir, "gone.go")))
	writeProjectFile(t, env, "test.md", "# Changed\n\nsecond line\n")

	onDeleted := createComment(t, env, "gone.go", 1)
	onUnchanged := createComment(t, env, "simple.md", 1)
	onLine := createComment(t, env, "test.md", 3)

	status, body := getCompare(t, env, "mode=uncommitted")
	require.Equal(t, http.StatusOK, status)
	p := placementsOf(t, body)
	assert.Equal(t, placement{File: "gone.go", Where: "file"}, p[fmt.Sprint(onDeleted)])
	assert.Equal(t, placement{File: "simple.md", Where: "other"}, p[fmt.Sprint(onUnchanged)])
	assert.Equal(t, placement{File: "test.md", Line: 3, Where: "line"}, p[fmt.Sprint(onLine)])
}

func TestE2E_Compare_ChangesLink(t *testing.T) {
	env := setupE2E(t)
	setupGitProject(t, env)

	for _, path := range []string{"/", "/test.md"} {
		resp, err := http.Get(env.BaseURL + "/projects" + env.ProjectDir + path)
		require.NoError(t, err)
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		assert.Contains(t, string(body), `class="changes-link"`, path)
	}
}

func TestE2E_Compare_ScriptServed(t *testing.T) {
	env := setupE2E(t)
	setupGitProject(t, env)

	resp, err := http.Get(env.BaseURL + "/static/compare.js")
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Contains(t, resp.Header.Get("Content-Type"), "javascript")

	_, body := getCompare(t, env, "")
	assert.Contains(t, body, `src="/static/compare.js"`)
	assert.Regexp(t, `<script nonce="[0-9a-f]{32}">`, body)
}

func TestE2E_Compare_NestedRepoAndSymlinks(t *testing.T) {
	env := setupE2E(t)
	setupGitProject(t, env)
	nested := filepath.Join(env.ProjectDir, "nested")
	runGit(t, env.ProjectDir, "init", "-q", nested)
	require.NoError(t, os.Symlink("/nonexistent", filepath.Join(env.ProjectDir, "dangling")))

	status, body := getCompare(t, env, "mode=uncommitted")
	require.Equal(t, http.StatusOK, status)
	assert.Contains(t, body, `data-path="dangling"`)
}

func TestE2E_Compare_LargeFileWithCommentStaysExpanded(t *testing.T) {
	env := setupE2E(t)
	setupGitProject(t, env)
	writeProjectFile(t, env, "big.txt", strings.Repeat("line\n", 1200))
	writeProjectFile(t, env, "big2.txt", strings.Repeat("line\n", 1200))
	createComment(t, env, "big.txt", 5)

	status, body := getCompare(t, env, "mode=uncommitted")
	require.Equal(t, http.StatusOK, status)
	assert.Contains(t, body, `<section class="diff-file" id="file-0" data-path="big.txt">`)
	assert.Contains(t, body, `<section class="diff-file collapsed" id="file-1" data-path="big2.txt">`)
	assert.Contains(t, body, `class="diff-comment-count" title="Unresolved comment threads">1</span>`)
}

func TestE2E_Compare_FileTree(t *testing.T) {
	env := setupE2E(t)
	setupGitProject(t, env)
	writeProjectFile(t, env, "src/app/main.go", "package main\n")
	writeProjectFile(t, env, "test.md", "# Changed\n")

	status, body := getCompare(t, env, "mode=uncommitted")
	require.Equal(t, http.StatusOK, status)
	assert.Contains(t, body, `<nav class="file-tree sidebar-panel" data-panel="files"`)
	assert.Contains(t, body, `<button type="button" class="sidebar-tab" role="tab" data-panel="threads">`)
	assert.Contains(t, body, `<nav class="thread-nav-list sidebar-panel" data-panel="threads"`)
	assert.Contains(t, body, `<summary class="tree-dir">src/app</summary>`)
	assert.Regexp(t, `<a class="tree-file" href="#file-0"[^>]*>\s*<span class="tree-file-name">main.go</span>`, body)
	assert.Regexp(t, `<a class="tree-file" href="#file-1"[^>]*>\s*<span class="tree-file-name">test.md</span>`, body)
}

func TestE2E_Compare_DiffsFollowTreeOrder(t *testing.T) {
	env := setupE2E(t)
	setupGitProject(t, env)
	writeProjectFile(t, env, "Z.md", "z\n")
	writeProjectFile(t, env, "src/a.go", "package a\n")

	_, body := getCompare(t, env, "mode=uncommitted")
	// Folders come first in the tree, so the src/ file's diff comes first too
	assert.Less(t,
		strings.Index(body, `<section class="diff-file" id="file-1" data-path="src/a.go">`),
		strings.Index(body, `<section class="diff-file" id="file-0" data-path="Z.md">`))
}

// getOK fetches a page that must load.
func getOK(t *testing.T, u string) string {
	t.Helper()
	status, body := getPage(t, u)
	require.Equal(t, http.StatusOK, status)
	return body
}

func TestE2E_DirectoryListing_GitMarkers(t *testing.T) {
	env := setupE2E(t)
	setupGitProject(t, env)
	writeProjectFile(t, env, "test.md", "# Changed\n")
	writeProjectFile(t, env, "fresh.md", "# Fresh\n")
	writeProjectFile(t, env, "plans/idea.md", "# Idea\n")

	body := getOK(t, env.BaseURL+"/projects"+env.ProjectDir+"/")
	entry := func(name string) string {
		start := strings.Index(body, ">\n                    "+name)
		require.GreaterOrEqual(t, start, 0, "entry %s not listed", name)
		rest := body[start:]
		return rest[:strings.Index(rest, "</li>")]
	}
	assert.Contains(t, entry("test.md"), ">edited</span>")
	assert.Contains(t, entry("fresh.md"), ">new</span>")
	assert.Contains(t, entry("plans/"), ">1 new</span")
	assert.NotContains(t, entry("plans/"), "edited")
	assert.NotContains(t, entry("simple.md"), "git-marker")
	assert.Contains(t, body, `class="git-legend"`)

	plans := getOK(t, env.BaseURL+"/projects"+env.ProjectDir+"/plans/")
	assert.Contains(t, plans, "git-marker-new")
}

func TestE2E_Viewer_DiffToggle(t *testing.T) {
	env := setupE2E(t)
	setupGitProject(t, env)
	writeProjectFile(t, env, "test.md", "# Changed\n")
	writeProjectFile(t, env, "simple.md", "# Simple, changed\n")

	viewer := getOK(t, env.BaseURL+"/projects"+env.ProjectDir+"/test.md")
	assert.Contains(t, viewer, "git-marker-edited")
	assert.Contains(t, viewer, `project?file=test.md" title="This file's changes"`)

	// The one-file compare page shows only that file, and links back to the rendered view
	status, body := getCompare(t, env, "file=test.md")
	require.Equal(t, http.StatusOK, status)
	assert.Contains(t, body, `data-path="test.md"`)
	assert.NotContains(t, body, `data-path="simple.md"`)
	assert.Contains(t, body, `href="/projects`+env.ProjectDir+`/test.md">Rendered</a>`)
	assert.Contains(t, body, `&file=test.md"`, "mode links keep the file")

	// The one-file page has a single toggle, in its breadcrumbs
	assert.Equal(t, 1, strings.Count(body, `class="view-toggle"`))

	// The full page has a toggle on each Markdown file's diff, and none on other files
	writeProjectFile(t, env, "notes.txt", "plain\n")
	_, body = getCompare(t, env, "mode=uncommitted")
	assert.Equal(t, 2, strings.Count(body, `class="view-toggle"`))
	assert.Contains(t, body, `href="/projects`+env.ProjectDir+`/test.md">Rendered</a>`)
	assert.Contains(t, body, `href="/projects`+env.ProjectDir+`/simple.md">Rendered</a>`)
	assert.NotContains(t, body, `/notes.txt">Rendered</a>`)

	// A file without changes says so
	writeProjectFile(t, env, "test.md", "# Changed\n")
	commitAll(t, env, "commit everything")
	_, body = getCompare(t, env, "mode=uncommitted&file=test.md")
	assert.Contains(t, body, "No changes to <code>test.md</code>")
}

func TestE2E_Viewer_NoToggleOutsideGit(t *testing.T) {
	env := setupE2E(t)
	_, err := env.runCLI(t, "register", "--project", env.ProjectDir)
	require.NoError(t, err)

	viewer := getOK(t, env.BaseURL+"/projects"+env.ProjectDir+"/test.md")
	assert.NotContains(t, viewer, "view-toggle")
	assert.NotContains(t, viewer, "git-marker")
}
