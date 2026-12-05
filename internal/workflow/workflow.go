// Package workflow parses Strata CI workflow files from .strata/workflows/*.yml.
package workflow

import (
	"fmt"
	"path"
	"strings"

	"gopkg.in/yaml.v3"
)

// Events that can start a run.
const (
	EventPush         = "push"
	EventMergeRequest = "merge_request"
)

// Workflow is one CI definition from a YAML file.
type Workflow struct {
	Name     string            `yaml:"name" json:"name"`
	On       Triggers          `yaml:"on" json:"on"`
	Required bool              `yaml:"required" json:"required"` // block merge when unset/failed on an MR
	Jobs     map[string]Job    `yaml:"jobs" json:"jobs"`
	Path     string            `json:"path,omitempty"` // repo-relative path of the file
}

// Triggers says when the workflow runs. An empty push.branches list means every branch.
// A present key enables that event even when its value is null (YAML `merge_request:`).
type Triggers struct {
	Push         *PushTrigger `json:"push,omitempty"`
	MergeRequest bool         `json:"mergeRequest,omitempty"`
}

// UnmarshalYAML accepts both `push: {}` / `push: {branches: [...]}` and a bare
// `merge_request:` (YAML null). A present key enables that event.
func (t *Triggers) UnmarshalYAML(value *yaml.Node) error {
	if value == nil {
		return nil
	}
	for i := 0; i+1 < len(value.Content); i += 2 {
		key := value.Content[i].Value
		val := value.Content[i+1]
		switch key {
		case "push":
			var p PushTrigger
			if val.Tag != "!!null" {
				if err := val.Decode(&p); err != nil {
					return err
				}
			}
			t.Push = &p
		case "merge_request":
			t.MergeRequest = true
		}
	}
	return nil
}

// PushTrigger limits push events to named branches (shell-style * and ? wildcards).
type PushTrigger struct {
	Branches []string `yaml:"branches" json:"branches,omitempty"`
}

// Job is a named group of steps run in order.
type Job struct {
	Steps []Step `yaml:"steps" json:"steps"`
}

// Step is one shell command.
type Step struct {
	Name string `yaml:"name" json:"name,omitempty"`
	Run  string `yaml:"run" json:"run"`
}

// Parse decodes one workflow YAML document and validates it.
func Parse(data []byte) (Workflow, error) {
	var wf Workflow
	if err := yaml.Unmarshal(data, &wf); err != nil {
		return Workflow{}, fmt.Errorf("parse workflow: %w", err)
	}
	wf.Name = strings.TrimSpace(wf.Name)
	if wf.Name == "" {
		return Workflow{}, fmt.Errorf("workflow name is required")
	}
	if wf.On.Push == nil && !wf.On.MergeRequest {
		return Workflow{}, fmt.Errorf("workflow %q: on.push or on.merge_request is required", wf.Name)
	}
	if len(wf.Jobs) == 0 {
		return Workflow{}, fmt.Errorf("workflow %q: at least one job is required", wf.Name)
	}
	for jobName, job := range wf.Jobs {
		if len(job.Steps) == 0 {
			return Workflow{}, fmt.Errorf("workflow %q job %q: at least one step is required", wf.Name, jobName)
		}
		for i, step := range job.Steps {
			if strings.TrimSpace(step.Run) == "" {
				return Workflow{}, fmt.Errorf("workflow %q job %q step %d: run is required", wf.Name, jobName, i+1)
			}
		}
	}
	return wf, nil
}

// Matches reports whether this workflow should run for the given event and branch.
func (w Workflow) Matches(event, branch string) bool {
	switch event {
	case EventPush:
		if w.On.Push == nil {
			return false
		}
		return matchBranches(w.On.Push.Branches, branch)
	case EventMergeRequest:
		return w.On.MergeRequest
	default:
		return false
	}
}

func matchBranches(patterns []string, branch string) bool {
	if len(patterns) == 0 {
		return true
	}
	for _, p := range patterns {
		ok, err := path.Match(p, branch)
		if err == nil && ok {
			return true
		}
	}
	return false
}

// OrderedJobs returns job names in a stable order (map iteration is random).
func (w Workflow) OrderedJobs() []string {
	names := make([]string, 0, len(w.Jobs))
	for name := range w.Jobs {
		names = append(names, name)
	}
	// Insertion order is not preserved by yaml.v3 into a map; sort for determinism.
	for i := 0; i < len(names); i++ {
		for j := i + 1; j < len(names); j++ {
			if names[j] < names[i] {
				names[i], names[j] = names[j], names[i]
			}
		}
	}
	return names
}

// Dir is the conventional path for workflow files inside a repository.
const Dir = ".strata/workflows"
