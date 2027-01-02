# Extension Scaffold

Behavior scenarios for `kumonosu extensions new`. The contract is
[Extension Subprocess IPC](https://github.com/prulloac/kumonosu-docs/blob/main/specs/extension-ipc.md).
Canonical request and response fixtures are the
`contract/v1/golden/extension-ipc` golden corpus.

## Scenario: an enrichment scaffold is created with manifest and fixtures

- Given an empty working directory with no `keywords` directory
- When I run `kumonosu extensions new --role enrichment keywords`
- Then the command exits `0`
- And a scaffold directory `keywords` is created in the working directory
- And the scaffold contains an executable named `kumonosu-keywords` with the executable bit set
- And the scaffold contains request and response fixture files drawn from the canonical
  `enrichment-request.json` and `enrichment-response.json` golden fixtures
- And the fixture files are valid JSON in the canonical enrichment request and response shapes
- And running `kumonosu-keywords --describe --json` returns a valid `kumonosu.extension/v1` manifest
- And the manifest declares `name: "keywords"`, a semantic `version`, and `roles: ["enrichment"]`

Executable coverage: `TestExtensionScaffoldEnrichmentManifestAndFixtures`.

## Scenario: every allowed role scaffolds its declaration and fixtures

- Given the extension roles accepted by the role registry: `enrichment`, `project`, `source`,
  `rerank`, `scorer`, `embedder` and `tokenizer`
- When I run `kumonosu extensions new --role <role> <name>` for each role in a clean working directory
- Then each command exits `0`
- And each generated manifest is valid `kumonosu.extension/v1` with the extension name and a semantic
  version
- And each manifest declares the selected role in `roles`, and no other role
- And for `project` and `source` the declared version satisfies the descriptor minimum
- And each scaffold includes request and response fixtures matching the canonical golden shape for
  that role
- And `embedder` uses the `embedding-*` golden fixtures, `project` uses the
  `project-analysis-*` fixtures, and `source` uses the `source-*` fixtures

Executable coverage: `TestExtensionScaffoldEveryRole`.

## Scenario: an invalid or unknown role is a usage error

- Given an empty working directory
- When I run `kumonosu extensions new --role telepathy keywords --json`
- Then the command exits `2`
- And the error code is `INVALID_REQUEST`
- And no scaffold directory or files are created

Executable coverage: `TestExtensionScaffoldInvalidRole`.

## Scenario: omitting the role is a usage error

- Given an empty working directory
- When I run `kumonosu extensions new keywords --json`
- Then the command exits `2`
- And the error code is `INVALID_REQUEST`
- And no scaffold directory or files are created

Executable coverage: `TestExtensionScaffoldMissingRole`.

## Scenario: invalid extension names are refused before writing

- Given invalid extension names such as `Keywords`, `bad_name` and `../escape`
- When I run `kumonosu extensions new --role enrichment <invalid-name>`
- Then the command exits `2`
- And the error code is `INVALID_REQUEST`
- And no scaffold directory or file is created
- And no file or directory is created outside the target location

Executable coverage: `TestExtensionScaffoldInvalidName`.

## Scenario: an existing destination is refused without modification

- Given the destination directory `keywords` already exists
- And it contains a file `sentinel.md` with known contents
- When I run `kumonosu extensions new --role enrichment keywords --json`
- Then the command exits `2`
- And the error code is `INVALID_REQUEST`
- And the error message contains `OUTPUT_EXISTS`
- And `sentinel.md` still has its original contents
- And no executable, fixture or other scaffold file is created or overwritten

Executable coverage: `TestExtensionScaffoldExistingDestinationRefused`, `TestExtensionScaffoldExistingFileAndSymlinkRefused`.

## Scenario: a missing target parent is refused

- Given an empty working directory
- When I run `kumonosu extensions new --role enrichment keywords --out ./missing/keywords --json`
- Then the command exits `2`
- And the error code is `INVALID_REQUEST`
- And no `missing` directory is created

Executable coverage: `TestExtensionScaffoldMissingParentRefused`.

## Scenario: the out flag selects a custom target

- Given an empty working directory
- When I run `kumonosu extensions new --role enrichment keywords --out ./custom --json`
- Then the command exits `0`
- And the scaffold directory `./custom` exists
- And the envelope result `directory` is the absolute cleaned path of `./custom`
- And the envelope result `files` lists paths relative to that directory

Executable coverage: `TestExtensionScaffoldOutFlag`.

## Scenario: human output reports the generated path and files

- Given an empty working directory
- When I run `kumonosu extensions new --role enrichment keywords`
- Then the command exits `0`
- And stdout names the generated scaffold directory
- And stdout names the generated executable and fixture files
- And every reported path exists

Executable coverage: `TestExtensionScaffoldHumanOutput`.

## Scenario: JSON output reports the generated path and files in one envelope

- Given an empty working directory
- When I run `kumonosu extensions new --role enrichment keywords --json`
- Then the command exits `0`
- And stdout is exactly one valid `kumonosu.cli/v1` success envelope
- And the envelope result reports the generated scaffold directory path
- And the envelope result lists the generated file paths, including the executable and fixture files
- And every reported path exists

Executable coverage: `TestExtensionScaffoldJSONOutput`.

## Scenario: scaffolding is local and writes only inside the target

- Given an empty working directory, an unchanged isolated `HOME` and `XDG` environment, and no
  network access
- When I run `kumonosu extensions new --role enrichment keywords --json`
- Then the command exits `0`
- And no network connection is attempted
- And every created or modified file is inside the target scaffold directory
- And no file is created in the working directory outside the target directory
- And no Kumonosu database, trust store or configuration file is created or modified

Executable coverage: `TestExtensionScaffoldWritesOnlyTarget`.

## Scenario: the scaffold passes the extension conformance check

- Given a scaffold generated by `kumonosu extensions new --role rerank demo`
- And its `kumonosu-demo` executable is discoverable by `kumonosu extensions check` (on `PATH`, or
  bundle-local and trusted)
- When I run `kumonosu extensions check demo <scaffold-dir> --json`
- Then the command exits `0`
- And the `manifest` check passes
- And the `rerank` check passes
- And the result `ok` is `true`

Executable coverage: `TestExtensionScaffoldConformanceCheck`, `TestExtensionScaffoldConformanceCheckRerank`.
