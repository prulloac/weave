# Extension Requirement Refusal

Behavior scenarios for the `requires` entries in extension manifests. The contract is in
[Extension Subprocess IPC §2.9](https://github.com/prulloac/kumonosu-docs/blob/main/specs/extension-ipc.md)
and the decision record is
[extension requirement enforcement](https://github.com/prulloac/kumonosu-docs/blob/main/architecture/adr/0014-extension-requirement-enforcement.md).

## Scenario: unmet core requirement refuses enrichment

- Given an extension `newer` whose manifest requires `kumonosu >= 0.12.0`
- And the running `kumonosu` is `0.10.1`
- When I run `kumonosu ingest <bundle> --with-enricher newer --json`
- Then the command exits `1`
- And the error code is `EXTENSION_REQUIREMENT_UNMET`
- And the error names the extension and the unmet requirement
- And no database is written

Executable coverage: `TestRequirementUnmetRefusesSelection`.

## Scenario: satisfied core requirement runs

- Given an extension `satisfied` whose manifest requires `kumonosu >= 0.8.0`
- And the running `kumonosu` is `0.10.1`
- When I run `kumonosu ingest <bundle> --with-enricher satisfied --json`
- Then the command exits `0`

Executable coverage: `TestRequirementSatisfiedRuns`.

## Scenario: unmet requirement refuses reranking without fallback

- Given an extension `newer` whose manifest requires `kumonosu >= 0.12.0`
- When I run `kumonosu search <bundle> <query> --rerank newer --json`
- Then the command exits `1` with `EXTENSION_REQUIREMENT_UNMET`
- And the core results are not returned as if the rerank had succeeded

Executable coverage: `TestRequirementUnmetRefusesRerank`.

## Scenario: missing companion extension refuses selection

- Given an extension `needshelper` whose manifest requires `helper >= 0.1.0`
- And no `kumonosu-helper` is installed
- When I run `kumonosu ingest <bundle> --with-enricher needshelper --json`
- Then the command exits `1` with `EXTENSION_REQUIREMENT_UNMET`
- And the error names `helper`

Executable coverage: `TestRequirementMissingCompanionRefuses`.

## Scenario: companion without a version refuses selection

- Given an extension `needshelper` whose manifest requires `helper >= 0.1.0`
- And `kumonosu-helper` is installed with a manifest that declares no `version`
- When I run `kumonosu ingest <bundle> --with-enricher needshelper --json`
- Then the command exits `1` with `EXTENSION_REQUIREMENT_UNMET`

Executable coverage: `TestRequirementUnversionedCompanionRefuses`.

## Scenario: unknown core version warns and treats the requirement as satisfied

- Given an extension `newer` whose manifest requires `kumonosu >= 0.12.0`
- And the running `kumonosu` is a development build with no release version
- When I run `kumonosu ingest <bundle> --with-enricher newer --json`
- Then the command exits `0`
- And stderr contains one warning that the requirement could not be compared

Executable coverage: `TestRequirementDevBuildWarns`.

## Scenario: unmet requirement refuses a codec

- Given a codec `newer` whose manifest requires `kumonosu >= 0.12.0`
- And the running `kumonosu` is `0.10.1`
- When a body is written with `--codec newer`
- Then the operation fails with `EXTENSION_REQUIREMENT_UNMET`
- And the codec is not invoked

Executable coverage: `engine/codecs/requirements_test.go` (`TestCodecRequirementUnmetRefusesCompress`).

## Scenario: development build warns on a codec requirement

- Given a codec `newer` whose manifest requires `kumonosu >= 0.12.0`
- And the running `kumonosu` is a development build
- When the codec is selected
- Then one warning reports that the requirement could not be compared
- And the codec runs

Executable coverage: `engine/codecs/requirements_test.go` (`TestCodecDevBuildWarnsAndRuns`).

## Scenario: unmet requirement refuses a crypto provider

- Given a crypto provider `newer` whose manifest requires `kumonosu >= 0.12.0`
- When a privacy directive selects `--provider newer`
- Then the command fails with `EXTENSION_REQUIREMENT_UNMET`
- And no provider is returned, so the local provider is not used as a fallback

Executable coverage: `engine/privacy/requirements_test.go` (`TestCryptoProviderRequirementUnmetRefuses`).

## Scenario: listing does not evaluate requirements

- Given an extension `newer` whose manifest requires `kumonosu >= 0.12.0`
- When I run `kumonosu extensions list <bundle> --json`
- Then the extension is listed by name and path
- And the output has no status field

Executable coverage: `TestRequirementListingUnchanged`.

## Scenario: unversioned source provider is refused

- Given a source provider `kumonosu-git` whose manifest declares no `version`
- And the running `kumonosu` is `0.11.0`
- When I run `kumonosu ingest <bundle> --source core=https://example.com/team/kumonosu.git --json`
- Then the command exits `1` with `EXTENSION_REQUIREMENT_UNMET`
- And the error says the provider requires version `0.11.0`
- And no legacy pull path runs in its place

Executable coverage: `TestResolveSourcesRefusesUnversionedProvider`.

## Scenario: unversioned project analyzer is refused

- Given a project analyzer `kumonosu-code` whose manifest declares the project role but no `version`
- And the running `kumonosu` is `0.11.0`
- When I run `kumonosu ingest <bundle> --with-enricher code --json`
- Then the command exits `1` with `EXTENSION_REQUIREMENT_UNMET`
- And core does not fall back to per-document enrichment

Executable coverage: `TestProjectExtensionRefusesUnversionedAnalyzer`.

## Scenario: descriptor minimum is accepted

- Given a project analyzer `kumonosu-code` whose manifest declares `version: 0.11.0`
- And the running `kumonosu` is `0.11.0`
- When I run `kumonosu ingest <bundle> --with-enricher code --json`
- Then the project analysis runs

Executable coverage: `TestProjectExtensionAcceptsVersionedAnalyzer`.

## Scenario: a development build warns about the descriptor minimum

- Given a source provider whose manifest declares no `version`
- And the running `kumonosu` is a development build
- When the provider is selected
- Then one warning reports that the descriptor minimum could not be compared
- And the provider runs

Executable coverage: `TestCheckDescriptorVersion` (development-build case).
