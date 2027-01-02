package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine"
	"github.com/prulloac/kumonosu/engine/operations"
)

func runKnowledgeCommand(command string, args []string, stdout, stderr io.Writer) int {
	jsonMode := contains(args, "--json")
	var (
		root             string
		dbPath           string
		docID            string
		title            *string
		tags             []string
		tagsSet          bool
		status           string
		scope            string
		wsRoot           string
		sourceType       string
		sourceURI        string
		sensitive        *bool
		deletedScope     string
		deletedSessionID string
		actor            string
		span             string
		replacement      string
		chunkID          string
		targetsJSON      string
		startVal         *int
		endVal           *int
		limitVal         *int
		sinceVal         *int64
	)

	var positionals []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		next := func() (string, error) {
			if i+1 >= len(args) {
				return "", fmt.Errorf("missing value for %s", arg)
			}
			i++
			return args[i], nil
		}
		var err error
		switch arg {
		case "--json":
			jsonMode = true
		case "--db":
			dbPath, err = next()
		case "--id":
			docID, err = next()
		case "--title":
			var v string
			v, err = next()
			title = &v
		case "--tag":
			var v string
			v, err = next()
			tags = append(tags, v)
			tagsSet = true
		case "--status":
			status, err = next()
		case "--scope":
			scope, err = next()
		case "--workspace-root":
			wsRoot, err = next()
		case "--source-type":
			sourceType, err = next()
		case "--source-uri":
			sourceURI, err = next()
		case "--sensitive":
			var v string
			v, err = next()
			if err == nil {
				b, parseErr := strconv.ParseBool(v)
				if parseErr != nil {
					err = fmt.Errorf("invalid --sensitive value %q", v)
				} else {
					sensitive = &b
				}
			}
		case "--deleted-scope":
			deletedScope, err = next()
		case "--session-id", "--deleted-session-id":
			deletedSessionID, err = next()
		case "--actor":
			actor, err = next()
		case "--span":
			span, err = next()
		case "--replacement":
			replacement, err = next()
		case "--chunk-id":
			chunkID, err = next()
		case "--targets":
			targetsJSON, err = next()
		case "--start":
			var v string
			v, err = next()
			if err == nil {
				n, parseErr := strconv.Atoi(v)
				if parseErr != nil {
					err = fmt.Errorf("invalid --start value %q", v)
				} else {
					startVal = &n
				}
			}
		case "--end":
			var v string
			v, err = next()
			if err == nil {
				n, parseErr := strconv.Atoi(v)
				if parseErr != nil {
					err = fmt.Errorf("invalid --end value %q", v)
				} else {
					endVal = &n
				}
			}
		case "--limit":
			var v string
			v, err = next()
			if err == nil {
				n, parseErr := strconv.Atoi(v)
				if parseErr != nil {
					err = fmt.Errorf("invalid --limit value %q", v)
				} else {
					limitVal = &n
				}
			}
		case "--since":
			var v string
			v, err = next()
			if err == nil {
				n, parseErr := strconv.ParseInt(v, 10, 64)
				if parseErr != nil {
					err = fmt.Errorf("invalid --since value %q", v)
				} else {
					sinceVal = &n
				}
			}
		default:
			if strings.HasPrefix(arg, "-") {
				return usageError(stdout, stderr, jsonMode, "unknown flag: "+arg)
			}
			positionals = append(positionals, arg)
		}
		if err != nil {
			return usageError(stdout, stderr, jsonMode, err.Error())
		}
	}

	if len(positionals) == 0 {
		return usageError(stdout, stderr, jsonMode, "bundle root path is required")
	}
	root = positionals[0]
	if docID == "" && len(positionals) > 1 {
		docID = positionals[1]
	}

	req := contractv1.OperationRequest{
		Path:   root,
		DB:     dbPath,
		Target: docID,
		Actor:  actor,
	}

	switch command {
	case "update":
		req.Op = contractv1.OpUpdate
		req.Title = title
		req.Tags = tags
		req.TagsSet = tagsSet
		req.Status = status
		req.Scope = scope
		req.DocWorkspaceRoot = wsRoot
		req.SourceType = sourceType
		req.SourceURI = sourceURI
		req.Sensitive = sensitive
	case "redact":
		req.Op = contractv1.OpRedact
		if targetsJSON != "" {
			var targets []contractv1.RedactTarget
			if err := json.Unmarshal([]byte(targetsJSON), &targets); err != nil {
				return usageError(stdout, stderr, jsonMode, "invalid --targets JSON: "+err.Error())
			}
			req.RedactTargets = targets
		} else {
			req.RedactTargets = []contractv1.RedactTarget{{
				Span:        span,
				Start:       startVal,
				End:         endVal,
				ChunkID:     chunkID,
				Replacement: replacement,
			}}
		}
	case "delete":
		req.Op = contractv1.OpDelete
		req.DeletedScope = deletedScope
		req.DeletedSessionID = deletedSessionID
	case "restore":
		req.Op = contractv1.OpRestore
	case "audit-log":
		req.Op = contractv1.OpAuditLog
		req.Limit = limitVal
	case "changes":
		req.Op = contractv1.OpChanges
		req.Since = sinceVal
		req.Limit = limitVal
	}

	exec := operations.New(version, engine.Options{})
	envelope := exec.Execute(context.Background(), req)
	if failure, ok := envelope.(contractv1.FailureEnvelope); ok {
		if jsonMode {
			_ = writeJSON(stdout, failure)
		} else {
			fmt.Fprintf(stderr, "error [%s]: %s\n", failure.Error.Code, failure.Error.Message)
		}
		return exitCodeFor(failure.Error.Code)
	}
	if jsonMode {
		_ = writeJSON(stdout, envelope)
		return 0
	}
	if success, ok := envelope.(contractv1.SuccessEnvelope); ok {
		_ = writeJSON(stdout, success.Result)
	}
	return 0
}
