package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// task is one micro task directory: prompt.md, hidden_test.ease, reference.ease.
type task struct {
	ID         string
	Prompt     string
	HiddenTest string
	Reference  string
}

func loadTasks(dir, filter string) ([]task, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var tasks []task
	for _, e := range entries {
		if !e.IsDir() || !matchesFilter(e.Name(), filter) {
			continue
		}
		t, err := readTask(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, t)
	}
	sort.Slice(tasks, func(i, j int) bool { return tasks[i].ID < tasks[j].ID })
	if len(tasks) == 0 {
		return nil, fmt.Errorf("no tasks in %s match %q", dir, filter)
	}
	return tasks, nil
}

func readTask(dir string) (task, error) {
	read := func(name string) (string, error) {
		b, err := os.ReadFile(filepath.Join(dir, name))
		return string(b), err
	}
	t := task{ID: filepath.Base(dir)}
	var err error
	if t.Prompt, err = read("prompt.md"); err != nil {
		return t, err
	}
	if t.HiddenTest, err = read("hidden_test.ease"); err != nil {
		return t, err
	}
	t.Reference, err = read("reference.ease")
	return t, err
}

// matchesFilter accepts comma-separated id prefixes; empty means all.
func matchesFilter(id, filter string) bool {
	if strings.TrimSpace(filter) == "" {
		return true
	}
	for p := range strings.SplitSeq(filter, ",") {
		if p = strings.TrimSpace(p); p != "" && strings.HasPrefix(id, p) {
			return true
		}
	}
	return false
}
