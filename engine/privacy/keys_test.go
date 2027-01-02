package privacy_test

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/prulloac/kumonosu/engine/privacy"
)

func writeSecurityFile(t *testing.T, root, content string, modTime time.Time) string {
	t.Helper()
	path := filepath.Join(root, ".kumonosu", "security.yaml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, modTime, modTime); err != nil {
		t.Fatal(err)
	}
	return path
}

func securityContent(entries ...string) string {
	var builder strings.Builder
	builder.WriteString("keys:\n")
	for _, entry := range entries {
		builder.WriteString("  ")
		builder.WriteString(entry)
		builder.WriteString("\n")
	}
	return builder.String()
}

func keyEntry(keyID, material string) string {
	return keyID + ": \"" + material + "\""
}

func decodeHexKey(t *testing.T, value string) []byte {
	t.Helper()
	decoded, err := hex.DecodeString(value)
	if err != nil {
		t.Fatal(err)
	}
	return decoded
}

func assertResolvedKey(t *testing.T, root, keyID, wantHex string) {
	t.Helper()
	got, err := privacy.ResolveKey(root, keyID)
	if err != nil {
		t.Fatalf("resolve %s: %v", keyID, err)
	}
	if want := decodeHexKey(t, wantHex); !bytes.Equal(got, want) {
		t.Fatalf("resolved key %s mismatch", keyID)
	}
}

func TestResolveKeyEnvironmentPrecedenceUpdatesImmediately(t *testing.T) {
	const keyID = "opt-c8-env-key"
	const envName = "KUMONOSU_KEY_OPT_C8_ENV_KEY"
	root := t.TempDir()
	fileKey := strings.Repeat("0a", 32)
	envKeyOne := strings.Repeat("0b", 32)
	envKeyTwo := strings.Repeat("0c", 32)
	writeSecurityFile(t, root, securityContent(keyEntry(keyID, fileKey)), time.Unix(1700000000, 0))

	t.Setenv(envName, "")
	assertResolvedKey(t, root, keyID, fileKey)

	t.Setenv(envName, envKeyOne)
	assertResolvedKey(t, root, keyID, envKeyOne)

	t.Setenv(envName, envKeyTwo)
	assertResolvedKey(t, root, keyID, envKeyTwo)

	t.Setenv(envName, "   ")
	assertResolvedKey(t, root, keyID, fileKey)
}

func TestResolveKeyFileCacheInvalidatesOnModTimeAndSize(t *testing.T) {
	const keyID = "opt-c8-sig-key"
	t.Setenv("KUMONOSU_KEY_OPT_C8_SIG_KEY", "")
	root := t.TempDir()
	base := time.Unix(1700000000, 0)
	first := strings.Repeat("11", 32)
	second := strings.Repeat("22", 32)
	third := strings.Repeat("33", 32)

	writeSecurityFile(t, root, securityContent(keyEntry(keyID, first)), base)
	for i := 0; i < 3; i++ {
		assertResolvedKey(t, root, keyID, first)
	}

	// Same size, changed modification time.
	writeSecurityFile(t, root, securityContent(keyEntry(keyID, second)), base.Add(time.Second))
	assertResolvedKey(t, root, keyID, second)
	assertResolvedKey(t, root, keyID, second)

	// Same modification time, changed size.
	expanded := securityContent(keyEntry(keyID, third)) + "# padding to change size\n"
	writeSecurityFile(t, root, expanded, base.Add(time.Second))
	assertResolvedKey(t, root, keyID, third)
}

func TestResolveKeyMissingFileAndRecreate(t *testing.T) {
	const keyID = "opt-c8-missing-key"
	t.Setenv("KUMONOSU_KEY_OPT_C8_MISSING_KEY", "")
	root := t.TempDir()
	base := time.Unix(1700000000, 0)
	first := strings.Repeat("44", 32)
	second := strings.Repeat("55", 32)

	if _, err := privacy.ResolveKey(root, keyID); !errors.Is(err, privacy.ErrKeyUnavailable) {
		t.Fatalf("missing security file: expected ErrKeyUnavailable, got %v", err)
	}
	if privacy.HasKey(root, keyID) {
		t.Fatal("missing security file must not resolve a key")
	}

	path := writeSecurityFile(t, root, securityContent(keyEntry(keyID, first)), base)
	assertResolvedKey(t, root, keyID, first)

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := privacy.ResolveKey(root, keyID); !errors.Is(err, privacy.ErrKeyUnavailable) {
		t.Fatalf("removed security file: expected ErrKeyUnavailable, got %v", err)
	}
	if privacy.HasKey(root, keyID) {
		t.Fatal("removed security file must not resolve a key")
	}

	// Recreate with the same mtime and size after the missing-file check.
	writeSecurityFile(t, root, securityContent(keyEntry(keyID, second)), base)
	assertResolvedKey(t, root, keyID, second)
}

func TestResolveKeyInvalidYAML(t *testing.T) {
	const keyID = "opt-c8-invalid-key"
	t.Setenv("KUMONOSU_KEY_OPT_C8_INVALID_KEY", "")
	root := t.TempDir()
	base := time.Unix(1700000000, 0)
	first := strings.Repeat("66", 32)
	second := strings.Repeat("77", 32)
	invalid := "keys:\n  " + keyID + ": \"" + first + "\"\n  broken: [\n"
	writeSecurityFile(t, root, invalid, base)

	_, err := privacy.ResolveKey(root, keyID)
	if !errors.Is(err, privacy.ErrKeyUnavailable) {
		t.Fatalf("invalid YAML: expected ErrKeyUnavailable, got %v", err)
	}
	if strings.Contains(err.Error(), first) {
		t.Fatal("invalid YAML error must not leak key material")
	}
	if privacy.HasKey(root, keyID) {
		t.Fatal("invalid security file must not resolve a key")
	}
	if _, repeated := privacy.ResolveKey(root, keyID); !errors.Is(repeated, privacy.ErrKeyUnavailable) {
		t.Fatalf("repeated invalid YAML: expected ErrKeyUnavailable, got %v", repeated)
	}

	writeSecurityFile(t, root, securityContent(keyEntry(keyID, second)), base.Add(time.Second))
	assertResolvedKey(t, root, keyID, second)
}

func TestResolveKeyIsolatesRootsAndKeyIDs(t *testing.T) {
	const keyIDOne = "opt-c8-root-key-one"
	const keyIDTwo = "opt-c8-root-key-two"
	t.Setenv("KUMONOSU_KEY_OPT_C8_ROOT_KEY_ONE", "")
	t.Setenv("KUMONOSU_KEY_OPT_C8_ROOT_KEY_TWO", "")
	base := time.Unix(1700000000, 0)
	firstOne := strings.Repeat("88", 32)
	firstTwo := strings.Repeat("99", 32)
	secondOne := strings.Repeat("aa", 32)
	secondTwo := strings.Repeat("bb", 32)
	rootOne := t.TempDir()
	rootTwo := t.TempDir()
	writeSecurityFile(t, rootOne, securityContent(
		keyEntry(keyIDOne, firstOne),
		keyEntry(keyIDTwo, firstTwo),
	), base)
	writeSecurityFile(t, rootTwo, securityContent(
		keyEntry(keyIDOne, secondOne),
		keyEntry(keyIDTwo, secondTwo),
	), base)

	for i := 0; i < 2; i++ {
		assertResolvedKey(t, rootOne, keyIDOne, firstOne)
		assertResolvedKey(t, rootTwo, keyIDOne, secondOne)
		assertResolvedKey(t, rootOne, keyIDTwo, firstTwo)
		assertResolvedKey(t, rootTwo, keyIDTwo, secondTwo)
	}
}

func TestResolveKeyConcurrentResolution(t *testing.T) {
	const keyIDOne = "opt-c8-concurrent-one"
	const keyIDTwo = "opt-c8-concurrent-two"
	t.Setenv("KUMONOSU_KEY_OPT_C8_CONCURRENT_ONE", "")
	t.Setenv("KUMONOSU_KEY_OPT_C8_CONCURRENT_TWO", "")
	rootOne := t.TempDir()
	rootTwo := t.TempDir()
	base := time.Unix(1700000000, 0)
	values := [][2]string{
		{strings.Repeat("10", 32), strings.Repeat("20", 32)},
		{strings.Repeat("30", 32), strings.Repeat("40", 32)},
	}
	for rootIndex, root := range []string{rootOne, rootTwo} {
		writeSecurityFile(t, root, securityContent(
			keyEntry(keyIDOne, values[rootIndex][0]),
			keyEntry(keyIDTwo, values[rootIndex][1]),
		), base)
	}

	type resolution struct {
		root   string
		keyID  string
		want   []byte
		source string
	}
	cases := make([]resolution, 0, 4)
	for rootIndex, root := range []string{rootOne, rootTwo} {
		for keyIndex, keyID := range []string{keyIDOne, keyIDTwo} {
			cases = append(cases, resolution{
				root:   root,
				keyID:  keyID,
				want:   decodeHexKey(t, values[rootIndex][keyIndex]),
				source: fmt.Sprintf("root %d key %s", rootIndex, keyID),
			})
		}
	}

	const workers = 16
	const iterations = 50
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for worker := 0; worker < workers; worker++ {
		wg.Add(1)
		go func(offset int) {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				testCase := cases[(i+offset)%len(cases)]
				got, err := privacy.ResolveKey(testCase.root, testCase.keyID)
				if err != nil {
					errs <- fmt.Errorf("%s: %w", testCase.source, err)
					return
				}
				if !bytes.Equal(got, testCase.want) {
					errs <- fmt.Errorf("%s: resolved key mismatch", testCase.source)
					return
				}
			}
		}(worker)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
}
