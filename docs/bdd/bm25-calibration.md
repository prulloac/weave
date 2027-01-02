# BDD: BM25 Calibration

Human-readable behavior cases for BM25 hybrid ranking and calibration.

**Spec reference:** [bm25-ranking.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/bm25-ranking.md)
**Go tests:** `cmd/kumonosu/bm25_calibration_bdd_test.go`, `engine/search/bm25_calibration_test.go`

BM25 explain evidence is a follow-up explain slice.

---

## Feature: Persistent Hybrid Ranking

### Scenario: Hybrid uses keyword plus normalized BM25 plus fuzzy

- **Given** the BM25 bundle is ingested into the default database
- **When** I run `kumonosu search <bundle> "alpha beta" --json` and again with `--mode hybrid --json`
- **Then** both responses are identical
- **And** at least one hybrid hit has `lexical_score > 0`
- **And** every hybrid hit satisfies
  `total_score = 0.2 * keyword_score + 0.4 * lexical_score + 0.4 * fuzzy_score`
- **And** keyword-only matches participate in the hybrid candidate set

### Scenario: Hybrid is deterministic

- **Given** the same ingested bundle
- **When** I run the same hybrid search twice
- **Then** the hybrid result lists are identical
- **And** ties break by total score descending then id ascending

### Scenario: Removed `--no-db` is rejected for hybrid search

- **Given** a bundle that has not been indexed
- **When** I run `kumonosu search <bundle> alpha --mode hybrid --no-db --json`
- **Then** the process exits `2`
- **And** the failure envelope reports `INVALID_REQUEST`
- **And** stderr says `--no-db was removed` and names SQLite

Executable coverage: `TestNoDBFlagRejectedAcrossCommands`.

Hybrid search has no in-memory fallback: it always combines persisted keyword, BM25 and fuzzy data.

---

## Feature: BM25 Calibration Corpus

### Scenario: BM25 cases meet their baseline

- **Given** the calibration corpus includes multi-token, field-weighting and phrase BM25 cases
- **When** I run the BM25 calibration suite
- **Then** NDCG@10 and MRR@10 meet the recorded BM25 baseline

### Scenario: Hybrid cases meet their baseline

- **Given** the calibration corpus includes typo, graph and keyword hybrid cases
- **When** I run the hybrid calibration suite
- **Then** NDCG@10 and MRR@10 meet the recorded hybrid baseline
- **And** the committed hybrid weights are keyword 0.20, lexical 0.40 and fuzzy 0.40

### Scenario: Calibration is reproducible

- **Given** the calibration corpus is unchanged
- **When** I run the calibration suite twice
- **Then** the measured metrics are identical
