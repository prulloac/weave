# BDD: Codec Extensions

Human-readable behavior cases for `kumonosu-codec-<name>` discovery, manifests and raw-byte compression.

**Spec reference:** [codec-extensions.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/codec-extensions.md)
**Go tests:** `cmd/kumonosu/codecs_bdd_test.go`, `engine/codecs/codecs_test.go`, `engine/codecs/check_test.go`, `storage/sqlite/schema_v7_test.go`

Core ships `none` and `zstd`. Any other codec is an extension. Codec extensions use raw stdin/stdout,
not `kumonosu.cli/v1` JSON.

---

## Feature: Discovery and Manifest

### Scenario: Built-ins and extensions are listed

- **Given** a bundle-local codec and a PATH codec
- **When** I run `kumonosu codecs list --json`
- **Then** `none` and `zstd` appear as built-ins
- **And** both extensions appear with their source and path
- **And** entries are sorted deterministically

### Scenario: Machine-readable manifest

- **When** I run `kumonosu-codec-<name> --describe --json`
- **Then** it returns `kumonosu.extension/v1`
- **And** it names the codec and its directions
- **And** the name matches the binary suffix

### Scenario: Invalid manifest makes the codec unavailable

- **Given** an extension with malformed `--describe --json`
- **When** I run `--codec <name>`
- **Then** the command exits `2`
- **And** the error code is `CODEC_PROTOCOL`

---

## Feature: Raw Transport

### Scenario: Compress and decompress round-trip

- **Given** a codec extension implementing both directions
- **When** core compresses a binary blob with `--codec <name>`
- **Then** the extension receives raw bytes on stdin
- **And** returns only codec bytes on stdout
- **And** the stored row records the codec name
- **When** I run `kumonosu show --out`
- **Then** the extension decompresses the row
- **And** the output matches the source bytes

### Scenario: Diagnostics do not corrupt output

- **Given** a codec that writes diagnostics to stderr
- **When** compression runs
- **Then** stderr is captured as diagnostics
- **And** stdout contains only codec bytes

### Scenario: Text-readable content does not invoke a codec

- **Given** a Markdown document or a source-code blob
- **When** I ingest with `--codec <name>`
- **Then** the body is stored in `body_raw`
- **And** `body_compressed` and `body_codec` are NULL
- **And** the extension is not invoked
- **And** the report counts one warning

---

## Feature: Selection and Availability

### Scenario: Binary default is zstd

- **Given** a binary blob and no `--codec`
- **When** I ingest with `--assets --asset-types application/pdf`
- **Then** `body_compressed` uses `zstd`
- **And** `body_codec` is `zstd`
- **And** no codec extension is invoked

### Scenario: Explicit missing codec fails before write

- **Given** no `kumonosu-codec-<name>` on disk
- **When** I ingest a binary blob with `--codec <name>`
- **Then** the command exits `2`
- **And** the error code is `CODEC_NOT_FOUND`
- **And** no document row is written

### Scenario: Missing stored codec fails reads

- **Given** a `body_compressed` row whose codec extension is not installed
- **When** I run `kumonosu show --out`
- **Then** the command fails with `CODEC_UNAVAILABLE`
- **And** no empty or partial bytes are returned

### Scenario: Custom codec decompression failure fails reads

- **Given** a `body_compressed` row whose custom codec rejects the stored bytes
- **When** I run `kumonosu show --out`
- **Then** the command fails with `BODY_DECODE_FAILED`
- **And** no empty or partial bytes are returned

Executable coverage: `TestMissingStoredCodecFailsRead`, `TestCustomCodecDecodeFailureFails`,
`TestMCPBlobResourceCodecFailures`.

### Scenario: LZ4 is an extension

- **Given** `kumonosu-codec-lz4` is not installed
- **When** I run `--codec lz4`
- **Then** the command fails with `CODEC_NOT_FOUND`
- **Given** the extension is installed
- **Then** `--codec lz4` round-trips, stores `body_compressed`, and records `body_codec = lz4`

---

## Feature: Failures and Limits

### Scenario: Non-zero exit aborts the write

- **Given** a codec that exits non-zero
- **When** I ingest a binary blob with that codec
- **Then** the transaction aborts
- **And** the error is `CODEC_FAILED`
- **And** no document row is written

Executable coverage: `TestCustomCodecNonZeroExitAbortsWrite`.

### Scenario: Timeout aborts the write

- **Given** a slow codec
- **When** I ingest with `--codec <name> --timeout 50ms`
- **Then** the error is `CODEC_TIMEOUT`
- **And** no document row is written

Executable coverage: `TestCodecTimeoutAbortsWrite`, `TestCodecTimeoutAbortsSync`, `TestCodecTimeoutAbortsRead`.

### Scenario: Oversized output is rejected

- **Given** a codec that expands output beyond the configured bound
- **When** compression or decompression runs
- **Then** the operation fails with `CODEC_FAILED`
- **And** no partial data is returned

Executable coverage: `TestCustomCodecOversizedOutputFails`.

### Scenario: Codec never receives the database path

- **When** a codec runs
- **Then** its environment contains no index path or key material
- **And** it cannot modify the bundle or database
