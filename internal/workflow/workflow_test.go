package workflow

import "testing"

func TestParseAndMatch(t *testing.T) {
	wf, err := Parse([]byte(`
name: ci
on:
  push:
    branches: [main, "feat-*"]
  merge_request:
required: true
jobs:
  test:
    steps:
      - name: Unit
        run: go test ./...
      - run: echo ok
`))
	if err != nil {
		t.Fatal(err)
	}
	if wf.Name != "ci" || !wf.Required || len(wf.Jobs["test"].Steps) != 2 {
		t.Fatalf("parsed = %+v", wf)
	}
	if !wf.Matches(EventPush, "main") || !wf.Matches(EventPush, "feat-x") || wf.Matches(EventPush, "other") {
		t.Fatal("push branch matching failed")
	}
	if !wf.Matches(EventMergeRequest, "anything") {
		t.Fatal("merge_request should match")
	}
}

func TestParsePushAllBranches(t *testing.T) {
	wf, err := Parse([]byte(`
name: all
on:
  push: {}
jobs:
  a:
    steps:
      - run: true
`))
	if err != nil {
		t.Fatal(err)
	}
	if !wf.Matches(EventPush, "whatever") || wf.Matches(EventMergeRequest, "x") {
		t.Fatal("expected push-all only")
	}
}

func TestParseRejectsEmpty(t *testing.T) {
	for _, bad := range []string{
		`name: x`,
		`name: x
on:
  push: {}`,
		`name: x
on:
  push: {}
jobs:
  a:
    steps:
      - name: no run`,
	} {
		if _, err := Parse([]byte(bad)); err == nil {
			t.Fatalf("expected error for %q", bad)
		}
	}
}
