# Pluggable Tokenizer

Behavior scenarios for the opt-in tokenizer role. The contract is
[Pluggable Tokenizer Role](https://github.com/prulloac/kumonosu-docs/blob/main/specs/tokenizer.md).

## Scenario: the default tokenizer is unchanged

- Given a bundle indexed without `--tokenizer`
- When I search or rebuild without one
- Then terms, scores, order and output are unchanged
- And the index records `builtin` as its tokenizer

Executable coverage: `TestTokenizerDefaultUnchanged`.

## Scenario: stemming matches related terms

- Given a tokenizer that stems `running` to `run`
- When I ingest and search for `run`
- Then a document containing `running` matches
- And the same search without the tokenizer does not match

Executable coverage: `TestTokenizerStemming`.

## Scenario: query expansions add terms

- Given a tokenizer that expands `db` to `database`
- When I search for `db`
- Then a document containing `database` matches
- And the expansion applies only to keyword and BM25 modes

Executable coverage: `TestTokenizerExpansion`.

## Scenario: a tokenizer change requires a rebuild

- Given an index built with tokenizer `a`
- When I search with tokenizer `b`
- Then the command exits `1` with `TOKENIZER_CHANGED`
- When I run `kumonosu rebuild --tokenizer b`
- Then the rebuild succeeds and the index records `b`

Executable coverage: `TestTokenizerChanged`.

## Scenario: persistent search uses the recorded tokenizer

- Given an index built with `--tokenizer a`
- When I search without `--tokenizer`
- Then the recorded tokenizer is used
- And no mismatch error is raised

Executable coverage: `TestTokenizerUsesRecorded`.

## Scenario: sync uses or records the tokenizer

- Given an index built with `--tokenizer stem`
- When files change and I run `kumonosu sync --tokenizer stem`
- Then new documents are indexed with the tokenizer terms
- And a later sync without `--tokenizer` keeps the recorded tokenizer
- And the recorded identity remains `stem`

Executable coverage: `TestTokenizerSync`.

## Scenario: oversized tokenizer input fails the write

- Given a document whose tokenized text exceeds 1 MiB
- When I ingest with a tokenizer
- Then the command exits `1` with `TOKENIZER_PROTOCOL`
- And no bundle row is committed

Executable coverage: `TestTokenizerOversizedInput`.

## Scenario: the optional language hint is omitted

- Given a tokenizer request from core
- Then the optional `language` field is absent today
- And extensions must accept requests without it

Executable coverage: `TestTokenizerLanguageHintOmitted`.

## Scenario: malformed responses and timeouts fail the write

- Given a tokenizer that returns invalid terms or exceeds the timeout
- When I ingest
- Then the write fails with `TOKENIZER_PROTOCOL` or `TOKENIZER_TIMEOUT`
- And no partial index is committed

Executable coverage: `TestTokenizerProtocol`, `TestTokenizerTimeout`.

## Scenario: removed `--no-db` is rejected

- Given a tokenizer would be selected for search
- When I run `kumonosu search --no-db --tokenizer <name>`
- Then the command exits `2`
- And the error reports `INVALID_REQUEST`
- And the message says `--no-db was removed` and names SQLite

Tokenization always applies to the persisted SQLite index; there is no transient fallback.

Executable coverage: `TestNoDBFlagRejectedAcrossCommands`.

## Scenario: privacy applies before tokenization

- Given an encrypted document
- When the tokenizer is invoked
- Then it receives `[redacted]` or no body, never ciphertext

Executable coverage: `TestTokenizerPrivacy`.

## Scenario: the tokenizer identity includes version and cache_key

- Given two tokenizer versions or `cache_key` values
- Then the index treats them as different identities and requires a rebuild

Executable coverage: `TestTokenizerIdentity`.
