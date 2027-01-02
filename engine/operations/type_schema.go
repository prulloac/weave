package operations

import (
	"errors"
	"fmt"
	"strings"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine/typeschema"
)

// typeSchemaFailure loads and applies .kumonosu/types schemas. It returns a failure code and message
// when the write must stop; permissive violations are emitted as warnings and do not stop it.
func (e *Executor) typeSchemaFailure(root string, bundle *contractv1.Bundle, permissive bool) (contractv1.ErrorCode, string, bool) {
	set, err := typeschema.Load(root)
	if err != nil {
		if errors.Is(err, typeschema.ErrUnsupported) {
			return contractv1.ErrTypeSchemaUnsupported, err.Error(), true
		}
		return contractv1.ErrTypeSchemaInvalid, err.Error(), true
	}
	if set.Empty() || bundle == nil {
		return "", "", false
	}
	var violations []string
	warnings := make([]string, 0)
	for _, concept := range bundle.Concepts {
		conceptViolations := set.Validate(concept)
		if len(conceptViolations) == 0 {
			continue
		}
		parts := make([]string, 0, len(conceptViolations))
		for _, violation := range conceptViolations {
			entry := fmt.Sprintf("%s: %s", violation.Path, violation.Message)
			violations = append(violations, entry)
			parts = append(parts, entry)
		}
		if permissive {
			warnings = append(warnings, strings.Join(parts, "; "))
		}
	}
	if len(violations) == 0 {
		return "", "", false
	}
	if permissive {
		for _, warning := range warnings {
			e.warn("type schema: %s", warning)
		}
		return "", "", false
	}
	message := "type schema violations: " + strings.Join(violations, "; ")
	return contractv1.ErrTypeSchemaInvalid, message, true
}
