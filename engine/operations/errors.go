package operations

import (
	"errors"
	"os"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine/codecs"
	"github.com/prulloac/kumonosu/engine/extensions"
	sqlitestore "github.com/prulloac/kumonosu/storage/sqlite"
)

type errorDomain int

const (
	domainStorage errorDomain = iota
	domainOpen
	domainExtension
)

type errorMapping struct {
	domain   errorDomain
	sentinel error
	code     contractv1.ErrorCode
	prefix   string
}

// operationErrorMappings is the single operations-boundary table for sentinel
// errors. Storage, bundle-open and extension errors share it so transport
// surfaces (CLI and MCP) receive one code per failure class.
var operationErrorMappings = []errorMapping{
	{domainStorage, os.ErrPermission, contractv1.ErrPermissionDenied, "permission denied: "},
	{domainStorage, os.ErrNotExist, contractv1.ErrInvalidRequest, "database does not exist: "},
	{domainStorage, sqlitestore.ErrDocumentIDConflict, contractv1.ErrDocumentIDConflict, ""},
	{domainStorage, sqlitestore.ErrIndexIncomplete, contractv1.ErrInvalidRequest, ""},
	{domainOpen, os.ErrPermission, contractv1.ErrPermissionDenied, "permission denied: "},
	{domainOpen, os.ErrNotExist, contractv1.ErrInvalidRoot, "path does not exist: "},
	{domainExtension, extensions.ErrNotFound, contractv1.ErrExtensionMissing, ""},
	{domainExtension, extensions.ErrUntrusted, contractv1.ErrExtensionUntrusted, ""},
	{domainExtension, extensions.ErrRequirementUnmet, contractv1.ErrExtensionRequirement, ""},
	{domainExtension, extensions.ErrTimeout, contractv1.ErrExtensionTimeout, ""},
	{domainExtension, extensions.ErrFailed, contractv1.ErrExtensionFailed, ""},
	{domainExtension, extensions.ErrProtocol, contractv1.ErrExtensionProto, ""},
	{domainExtension, ErrTokenizerNotFound, contractv1.ErrTokenizerNotFound, ""},
	{domainExtension, ErrTokenizerChanged, contractv1.ErrTokenizerChanged, ""},
	{domainExtension, ErrTokenizerProtocol, contractv1.ErrTokenizerProtocol, ""},
	{domainExtension, ErrTokenizerTimeout, contractv1.ErrTokenizerTimeout, ""},
}

var errorFallbacks = map[errorDomain]errorMapping{
	domainStorage:   {domain: domainStorage, code: contractv1.ErrInvalidRequest, prefix: "cannot open database: "},
	domainOpen:      {domain: domainOpen, code: contractv1.ErrInvalidRoot, prefix: "cannot open bundle: "},
	domainExtension: {domain: domainExtension, code: contractv1.ErrExtensionFailed},
}

func mapDomainError(domain errorDomain, err error) (contractv1.ErrorCode, string) {
	for _, mapping := range operationErrorMappings {
		if mapping.domain == domain && errors.Is(err, mapping.sentinel) {
			return mapping.code, mapping.prefix + err.Error()
		}
	}
	fallback := errorFallbacks[domain]
	return fallback.code, fallback.prefix + err.Error()
}

type codedError struct {
	code    contractv1.ErrorCode
	message string
}

func (e *codedError) Error() string { return e.message }

func mapStorageError(err error) (contractv1.ErrorCode, string) {
	if code, ok := codecErrorCode(err); ok {
		return code, err.Error()
	}
	return mapDomainError(domainStorage, err)
}

func mapOpenError(err error) (contractv1.ErrorCode, string) {
	if code, ok := codecErrorCode(err); ok {
		return code, err.Error()
	}
	return mapDomainError(domainOpen, err)
}

func codecErrorCode(err error) (contractv1.ErrorCode, bool) {
	var codecErr *codecs.Error
	if !errors.As(err, &codecErr) {
		return "", false
	}
	switch codecErr.Code {
	case "CODEC_NOT_FOUND":
		return contractv1.ErrCodecNotFound, true
	case "CODEC_UNAVAILABLE":
		return contractv1.ErrCodecUnavailable, true
	case "CODEC_TIMEOUT":
		return contractv1.ErrCodecTimeout, true
	case "CODEC_PROTOCOL":
		return contractv1.ErrCodecProtocol, true
	case "CODEC_FAILED":
		return contractv1.ErrCodecFailed, true
	case "BODY_DECODE_FAILED":
		return contractv1.ErrBodyDecode, true
	case "EXTENSION_REQUIREMENT_UNMET":
		return contractv1.ErrExtensionRequirement, true
	case "EXTENSION_UNTRUSTED":
		return contractv1.ErrExtensionUntrusted, true
	default:
		return contractv1.ErrCodecFailed, true
	}
}

func extensionErrorCode(err error) contractv1.ErrorCode {
	code, _ := mapDomainError(domainExtension, err)
	return code
}
