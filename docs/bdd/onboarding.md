# BDD: Onboarding and Completion

Human-readable behavior cases for the start screen, empty states and shell completion.

**Spec reference:** [optimization.md § O2](https://github.com/prulloac/kumonosu-docs/blob/main/specs/optimization.md)
**Go tests:** `cmd/kumonosu/onboarding_bdd_test.go`

---

## Feature: Start here

### Scenario: No arguments show the quickstart

- **When** I run `kumonosu` with no arguments
- **Then** stdout contains `start here`
- **And** shows `kumonosu ingest` and `kumonosu search`
- **And** does not dump the full command reference

### Scenario: Help still shows the full reference

- **When** I run `kumonosu --help` or `kumonosu help`
- **Then** the grouped command reference is printed

---

## Feature: Empty states

### Scenario: Empty list suggests ingest

- **When** no concepts match the filters
- **Then** the command exits `0`
- **And** the hint mentions `kumonosu ingest <path>`

### Scenario: No extensions suggests installation

- **When** `kumonosu extensions list` finds nothing
- **Then** the command exits `0`
- **And** the hint names `.kumonosu/bin` or `PATH`

### Scenario: Unindexed bundle names the next command

- **When** a read targets an unindexed bundle
- **Then** the error code is `BUNDLE_NOT_INDEXED`
- **And** the hint contains `kumonosu ingest <path>`

---

## Feature: Completion

### Scenario: Supported shells print scripts

- **When** I run `kumonosu completion bash|zsh|fish`
- **Then** the matching completion script is printed on stdout
- **And** it includes the command names

### Scenario: Unknown shell fails

- **When** I run `kumonosu completion powershell`
- **Then** the command exits `2`

### Scenario: Completion help

- **When** I run `kumonosu completion --help` or `kumonosu help completion`
- **Then** usage and examples are printed
