package privacy

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strings"
	"unicode"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
)

func encryptString(value string, key []byte) (string, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrDecrypt, err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrDecrypt, err)
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nil, nonce, []byte(value), nil)
	return envelope + base64.StdEncoding.EncodeToString(append(nonce, sealed...)), nil
}
func decryptString(value string, key []byte) (string, error) {
	if !strings.HasPrefix(value, envelope) {
		return "", fmt.Errorf("%w: missing envelope", ErrDecrypt)
	}
	payload, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(value, envelope))
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrDecrypt, err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrDecrypt, err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrDecrypt, err)
	}
	if len(payload) < gcm.NonceSize() {
		return "", fmt.Errorf("%w: short payload", ErrDecrypt)
	}
	plain, err := gcm.Open(nil, payload[:gcm.NonceSize()], payload[gcm.NonceSize():], nil)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrDecrypt, err)
	}
	return string(plain), nil
}
func tokenizeText(value string, key []byte) string {
	return mapRuns(value, func(run string) string {
		return "tok" + hexMAC(key, strings.ToLower(run))
	})
}
func hashText(value string, key []byte) string {
	return "hash" + hexMAC(key, normalizeText(value))
}
func normalizeText(value string) string {
	return strings.Join(strings.Fields(strings.ToLower(value)), " ")
}
func hexMAC(key []byte, value string) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(value))
	return fmt.Sprintf("%x", mac.Sum(nil))
}
func mapRuns(value string, transform func(string) string) string {
	var builder strings.Builder
	start := -1
	for index, char := range value {
		if unicode.IsLetter(char) || unicode.IsDigit(char) {
			if start < 0 {
				start = index
			}
			continue
		}
		if start >= 0 {
			builder.WriteString(transform(value[start:index]))
			start = -1
		}
		builder.WriteRune(char)
	}
	if start >= 0 {
		builder.WriteString(transform(value[start:]))
	}
	return builder.String()
}

// DecryptBody restores encrypted content with the built-in local provider.
func DecryptBody(
	root string,
	body string,
	directive *contractv1.PrivacyDirective,
	spans []Span,
) (string, error) {
	return DecryptBodyWith(context.Background(), root, body, directive, spans, nil)
}

// DecryptBodyWith restores encrypted content using the given provider.
func DecryptBodyWith(
	ctx context.Context,
	root string,
	body string,
	directive *contractv1.PrivacyDirective,
	spans []Span,
	provider Provider,
) (string, error) {
	if provider != nil {
		if directive == nil || directive.KeyID == "" {
			return "", fmt.Errorf("%w: missing directive", ErrDecrypt)
		}
		if directive.Policy != contractv1.PrivacyEncrypt {
			return "", fmt.Errorf("%w: external providers only decrypt whole bodies", ErrProvider)
		}
		algorithm := directive.Provider
		if algorithm == "" {
			algorithm = providerAES
		}
		if err := validateProviderCapability(ctx, provider, "decrypt", algorithm); err != nil {
			return "", err
		}
		return provider.Decrypt(ctx, algorithm, directive.KeyID, directive.KeyVersion, strings.TrimSpace(body))
	}
	if directive != nil && directive.Policy == contractv1.PrivacyEncrypt &&
		strings.HasPrefix(strings.TrimSpace(body), envelope) {
		key, err := ResolveKey(root, directive.KeyID)
		if err != nil {
			return "", err
		}
		return decryptString(strings.TrimSpace(body), key)
	}

	result := body
	index := 0
	spanIndex := 0
	for {
		location := strings.Index(result[index:], envelope)
		if location < 0 {
			break
		}
		start := index + location
		end := start + len(envelope)
		for end < len(result) && isBase64(result[end]) {
			end++
		}
		keyID := ""
		if directive != nil {
			keyID = directive.KeyID
		}
		if spanIndex < len(spans) {
			keyID = spans[spanIndex].KeyID
		}
		spanIndex++
		if keyID == "" {
			return "", fmt.Errorf("%w: no key id for inline envelope", ErrDecrypt)
		}
		key, err := ResolveKey(root, keyID)
		if err != nil {
			return "", err
		}
		plain, err := decryptString(result[start:end], key)
		if err != nil {
			return "", err
		}
		result = result[:start] + plain + result[end:]
		index = start + len(plain)
	}
	return result, nil
}
func isBase64(char byte) bool {
	return char >= 'A' && char <= 'Z' ||
		char >= 'a' && char <= 'z' ||
		char >= '0' && char <= '9' ||
		char == '+' || char == '/' || char == '='
}

// StateFor returns the presentation state for one concept.
func StateFor(concept contractv1.OkfConcept) *contractv1.PrivacyState {
	if concept.Privacy == nil || concept.Privacy.Policy == contractv1.PrivacyNone {
		return nil
	}
	return &contractv1.PrivacyState{
		Policy:   concept.Privacy.Policy,
		Provider: concept.Privacy.Provider,
		KeyID:    concept.Privacy.KeyID,
		Redacted: concept.Privacy.Policy == contractv1.PrivacyEncrypt,
	}
}
