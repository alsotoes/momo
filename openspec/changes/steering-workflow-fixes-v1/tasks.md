# Tasks: Steering Rules and AI Flying Solo Workflow Fixes v1

## Implementation

- [x] Amend `openspec/config.yaml` Rules 55, 71, 73, 76, 86; add Rules 96, 97
- [x] Update `.github/scripts/ai_reviewer.py` docs-only approval + helper
- [x] Add unit tests in `.github/scripts/test_ai_reviewer_gates.py`
- [x] Update `docs/AI_FLYING_SOLO.md` pre-flight, Steps 1/10/11/14, Rule 83 refs, context tools
- [x] Update `docs/blog/WRITING_GUIDE.md` bidirectional related links

## Verification

- [x] `python3 .github/scripts/test_ai_reviewer_gates.py` passes
- [x] `make lint` / reviewer script tests pass (`eval_ai_reviewer.py --mode offline`)
- [x] `python3 .github/scripts/ai_workflow_check.py` passes
- [x] `python3 .github/scripts/blog_check.py` passes
- [x] `make adr-sync && make adr-sync-check` passes

## Compliance

- [x] OpenSpec change authored (Rule 73)
- [x] ADR generated via `make adr-sync` + no-blog justification (Rule 76/77/78)
- [x] PR links tracking issue #1491 (Rule 11)
