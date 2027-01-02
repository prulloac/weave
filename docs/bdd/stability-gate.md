---
type: behavior
title: "1.0 Stability Gate Behavior Scenarios"
description: "Behavior cases for the portable stability-window script and its eligibility decisions."
tags:
  - "behavior"
  - "release"
  - "stability"
  - "issues"
status: stable
---

# Behavior Scenarios: 1.0 Stability Gate

Specification: [stability-gate.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/stability-gate.md)

Go tests: `cmd/kumonosu/stability_gate_bdd_test.go`

The gate uses one configurable window start (default `2026-11-25`) and compares calendar dates
portably without GNU-only `date` flags. `STABILITY_TODAY` overrides the evaluation date in tests.

## Feature: Window calculation

### Scenario: Default window starts at the current release date

- **Given** the default gate configuration
- **When** the gate evaluates 2026-12-24
- **Then** the window start is `2026-11-25`
- **And** the status is not eligible with one day remaining

### Scenario: Thirty elapsed days are eligible

- **When** the gate evaluates 2026-12-25 with no open confirmed defects
- **Then** 30 days have elapsed
- **And** the status is eligible

### Scenario: Open confirmed defects block the gate

- **Given** two open `confirmed-defect` issues
- **When** the gate evaluates any date
- **Then** it reports blocked and exits `1`

### Scenario: Explicit start date and invalid input

- **When** the gate is passed an explicit start date
- **Then** that date replaces the default or environment value
- **When** a date argument is malformed
- **Then** the script exits `2` with an invalid-date diagnostic
