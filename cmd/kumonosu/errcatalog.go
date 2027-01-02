package main

import (
	"fmt"
	"io"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
)

type errorPolicy struct {
	exit int
	hint string
}

var errorPolicies = map[contractv1.ErrorCode]errorPolicy{
	contractv1.ErrInvalidRequest:        {2, "run `kumonosu --help` or `kumonosu help <command>`"},
	contractv1.ErrInvalidRoot:           {2, "check the bundle path and permissions"},
	contractv1.ErrPermissionDenied:      {3, "check file and directory permissions"},
	contractv1.ErrParseError:            {1, "run `kumonosu parse <path>` for validation details"},
	contractv1.ErrConceptNotFound:       {1, "run `kumonosu list <path>` to see available ids"},
	contractv1.ErrDocumentIDConflict:    {1, "use a different id or remove the conflicting source file"},
	contractv1.ErrPathNotFound:          {1, "verify both ids and the links between them"},
	contractv1.ErrBundleNotIndexed:      {1, "run `kumonosu ingest <path>` first"},
	contractv1.ErrPrivacyDirective:      {1, "run `kumonosu parse <path>` for directive warnings"},
	contractv1.ErrPrivacyKey:            {3, "set KUMONOSU_KEY_<ID> or add the key to .kumonosu/security.yaml"},
	contractv1.ErrPrivacyProvider:       {3, "check the provider algorithm against `kumonosu-crypto-<name> --capabilities`"},
	contractv1.ErrPrivacyDecrypt:        {3, "check the key version and ciphertext"},
	contractv1.ErrExtensionMissing:      {2, "run `kumonosu extensions list <path>`"},
	contractv1.ErrExtensionRequirement:  {1, "upgrade kumonosu or the companion extension named in the message; the extension was not run"},
	contractv1.ErrExtensionUntrusted:    {1, "run `kumonosu extensions trust <name> <path>` after reviewing the executable"},
	contractv1.ErrSourceNotFound:        {1, "run `kumonosu source list --workspace <dir>` to see registered aliases"},
	contractv1.ErrSourceUnsupported:     {2, "upgrade the source provider or use one that declares the requested capability"},
	contractv1.ErrTypeSchemaInvalid:     {1, "fix .kumonosu/types/<type>.schema.json or the document frontmatter"},
	contractv1.ErrTypeSchemaUnsupported: {1, "remove remote $ref entries; type schemas resolve locally only"},
	contractv1.ErrTokenizerNotFound:     {2, "install kumonosu-<name> or choose a discovered tokenizer"},
	contractv1.ErrTokenizerChanged:      {1, "run `kumonosu rebuild <path> --tokenizer <name>`"},
	contractv1.ErrTokenizerProtocol:     {1, "check the tokenizer kumonosu.cli/v1 response"},
	contractv1.ErrTokenizerTimeout:      {1, "increase `--timeout` or check the tokenizer"},
	contractv1.ErrDestinationExists:     {1, "choose a destination that does not exist"},
	contractv1.ErrMoveFailed:            {1, "the move was rolled back; resolve the file or index error and retry"},
	contractv1.ErrExtensionTimeout:      {1, "increase `--timeout` or check the extension"},
	contractv1.ErrExtensionFailed:       {1, "run the extension manually to see stderr"},
	contractv1.ErrExtensionProto:        {1, "check the extension kumonosu.cli/v1 payload"},
	contractv1.ErrExtensionDataInvalid:  {1, "check the extension data manifest, key and metadata"},
	contractv1.ErrExtensionDataTooLarge: {1, "reduce the file, manifest or workspace size"},
	contractv1.ErrExtensionDataQuota:    {1, "remove unused extension data or reduce the artifact set"},
	contractv1.ErrExtensionDataNotFound: {1, "run `kumonosu extensions data list <path>`"},
	contractv1.ErrAssetTypesRequired:    {2, "pass --asset-types or use an extension that advertises asset types"},
	contractv1.ErrBlobsRequireDB:        {2, "disable --assets or use a SQLite database"},
	contractv1.ErrCodecNotFound:         {2, "install kumonosu-codec-<name> or choose a built-in codec"},
	contractv1.ErrCodecUnavailable:      {1, "install the stored codec extension or rebuild the bundle"},
	contractv1.ErrCodecFailed:           {1, "run the codec manually to see stderr"},
	contractv1.ErrCodecTimeout:          {1, "increase --timeout or check the codec"},
	contractv1.ErrCodecProtocol:         {1, "check the codec --describe --json manifest"},
	contractv1.ErrBodyDecode:            {1, "rebuild the bundle from its source files"},
	contractv1.ErrConfirmation:          {2, "pass `--yes` after reviewing the warning"},
	contractv1.ErrInternal:              {1, "rerun with `--json` for details"},
}

func exitCodeFor(code contractv1.ErrorCode) int {
	if policy, ok := errorPolicies[code]; ok {
		return policy.exit
	}
	return 1
}

func hintFor(code contractv1.ErrorCode) string {
	return errorPolicies[code].hint
}

func printOperationError(writer io.Writer, code contractv1.ErrorCode, message string) {
	fmt.Fprintf(writer, "kumonosu: %s: %s\n", code, message)
	if hint := hintFor(code); hint != "" {
		fmt.Fprintf(writer, "hint: %s\n", hint)
	}
}
