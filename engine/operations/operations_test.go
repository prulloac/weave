package operations_test

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	contractv1 "github.com/prulloac/weave/contract/v1"
	"github.com/prulloac/weave/engine"
	"github.com/prulloac/weave/engine/operations"
)

func executor() *operations.Executor {
	return operations.New("test", engine.Options{})
}

func successResult(t *testing.T, value any) any {
	t.Helper()
	envelope, ok := value.(contractv1.SuccessEnvelope)
	if !ok {
		t.Fatalf("expected success envelope, got %T", value)
	}
	if !envelope.OK {
		t.Fatalf("expected ok=true")
	}
	return envelope.Result
}

func failureResult(t *testing.T, value any) contractv1.OperationError {
	t.Helper()
	envelope, ok := value.(contractv1.FailureEnvelope)
	if !ok {
		t.Fatalf("expected failure envelope, got %T", value)
	}
	if envelope.OK {
		t.Fatalf("expected ok=false")
	}
	return envelope.Error
}

func fixture() string {
	return filepath.Join("..", "..", "contract/v1/golden/bundles/okf-bundle")
}

func indexedExecutor(t *testing.T, roots ...string) (*operations.Executor, string) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "index.db")
	exec := executor()
	for _, root := range roots {
		result := successResult(t, exec.Execute(context.Background(), contractv1.OperationRequest{
			Op:     contractv1.OpIngest,
			Path:   root,
			DB:     dbPath,
			Strict: true,
		}))
		if _, ok := result.(contractv1.IngestReport); !ok {
			t.Fatalf("expected IngestReport, got %T", result)
		}
	}
	return exec, dbPath
}

func TestContractDiscovery(t *testing.T) {
	result := successResult(t, executor().Execute(context.Background(), contractv1.OperationRequest{
		Op: contractv1.OpContract,
	}))
	info, ok := result.(contractv1.ContractInfo)
	if !ok {
		t.Fatalf("expected ContractInfo, got %T", result)
	}
	if info.Contract != operations.ContractVersion || info.CLI != operations.CLIVersion {
		t.Fatalf("unexpected versions: %+v", info)
	}
	if len(info.Operations) != 20 {
		t.Fatalf("expected 20 operations, got %d", len(info.Operations))
	}
	if len(info.Errors) == 0 {
		t.Fatal("expected error codes")
	}
}

func TestAudit(t *testing.T) {
	exec, dbPath := indexedExecutor(t, fixture())
	result := successResult(t, exec.Execute(context.Background(), contractv1.OperationRequest{
		Op:     contractv1.OpAudit,
		Path:   fixture(),
		DB:     dbPath,
		FailOn: contractv1.AuditFailOnError,
	}))
	report, ok := result.(contractv1.AuditReport)
	if !ok {
		t.Fatalf("expected AuditReport, got %T", result)
	}
	if report.FailOn != contractv1.AuditFailOnError {
		t.Fatalf("unexpected fail_on: %s", report.FailOn)
	}
	if report.Summary.Concepts != 5 {
		t.Fatalf("expected 5 concepts, got %d", report.Summary.Concepts)
	}
	found := false
	for _, finding := range report.Findings {
		if finding.Code == contractv1.AuditMissingType {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected MISSING_TYPE, got %+v", report.Findings)
	}
}

func TestRelate(t *testing.T) {
	root := filepath.Join("..", "..", "cmd/weave/testdata/relate/chain")
	exec, dbPath := indexedExecutor(t, root)
	depth := 2
	result := successResult(t, exec.Execute(context.Background(), contractv1.OperationRequest{
		Op:        contractv1.OpRelate,
		Path:      root,
		DB:        dbPath,
		Target:    "concepts/x",
		Depth:     &depth,
		Direction: contractv1.RelateBoth,
	}))
	relate, ok := result.(contractv1.RelateResult)
	if !ok {
		t.Fatalf("expected RelateResult, got %T", result)
	}
	if relate.Root != "concepts/x" || relate.Depth != 2 || relate.Direction != contractv1.RelateBoth {
		t.Fatalf("unexpected header: %+v", relate)
	}
	if len(relate.Nodes) != 3 {
		t.Fatalf("expected 3 nodes, got %d", len(relate.Nodes))
	}
}

func TestExplain(t *testing.T) {
	root := filepath.Join("..", "search", "testdata", "bundle")
	exec, dbPath := indexedExecutor(t, root)
	topK := 10
	result := successResult(t, exec.Execute(context.Background(), contractv1.OperationRequest{
		Op:     contractv1.OpExplain,
		Path:   root,
		DB:     dbPath,
		Query:  "oauth",
		Target: "oauth-token-rotation",
		Mode:   contractv1.SearchHybrid,
		TopK:   &topK,
	}))
	explain, ok := result.(contractv1.ExplainResult)
	if !ok {
		t.Fatalf("expected ExplainResult, got %T", result)
	}
	if !explain.Found || explain.ID != "oauth-token-rotation" {
		t.Fatalf("unexpected explanation: %+v", explain)
	}
}

func TestIngestAndReadFromDB(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "index.db")
	root := filepath.Join("..", "..", "cmd/weave/testdata/audit/clean")

	result := successResult(t, executor().Execute(context.Background(), contractv1.OperationRequest{
		Op:     contractv1.OpIngest,
		Path:   root,
		DB:     dbPath,
		Strict: true,
	}))
	report, ok := result.(contractv1.IngestReport)
	if !ok {
		t.Fatalf("expected IngestReport, got %T", result)
	}
	if report.Documents != 2 || report.Edges != 2 || report.Mode != "strict" {
		t.Fatalf("unexpected report: %+v", report)
	}

	parsed := successResult(t, executor().Execute(context.Background(), contractv1.OperationRequest{
		Op:   contractv1.OpParse,
		Path: root,
		DB:   dbPath,
	}))
	bundle, ok := parsed.(*contractv1.Bundle)
	if !ok {
		t.Fatalf("expected Bundle, got %T", parsed)
	}
	if len(bundle.Concepts) != 2 {
		t.Fatalf("expected 2 concepts, got %d", len(bundle.Concepts))
	}
}

func TestParseAndGraph(t *testing.T) {
	exec, dbPath := indexedExecutor(t, fixture())

	bundleResult := successResult(t, exec.Execute(context.Background(), contractv1.OperationRequest{
		Op:   contractv1.OpParse,
		Path: fixture(),
		DB:   dbPath,
	}))
	bundle, ok := bundleResult.(*contractv1.Bundle)
	if !ok {
		t.Fatalf("expected *Bundle, got %T", bundleResult)
	}
	if len(bundle.Concepts) != 5 {
		t.Fatalf("expected 5 concepts, got %d", len(bundle.Concepts))
	}

	graphResult := successResult(t, exec.Execute(context.Background(), contractv1.OperationRequest{
		Op:   contractv1.OpGraph,
		Path: fixture(),
		DB:   dbPath,
	}))
	graph, ok := graphResult.(contractv1.Graph)
	if !ok {
		t.Fatalf("expected Graph, got %T", graphResult)
	}
	if len(graph.Nodes) != 5 {
		t.Fatalf("expected 5 nodes, got %d", len(graph.Nodes))
	}
	if len(graph.Edges) != 5 {
		t.Fatalf("expected 5 edges, got %d", len(graph.Edges))
	}
}

func TestNavigationOperations(t *testing.T) {
	exec, dbPath := indexedExecutor(t, fixture())
	ctx := context.Background()
	path := fixture()

	searchResult := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpSearch, Path: path, DB: dbPath, Query: "graph", Mode: contractv1.SearchHybrid,
	}))
	response, ok := searchResult.(contractv1.SearchResponse)
	if !ok {
		t.Fatalf("expected SearchResponse, got %T", searchResult)
	}
	if len(response.Hybrid) == 0 {
		t.Fatal("expected hybrid results")
	}
	if response.Hybrid[0].ID != "concepts/node-graph-engine" {
		t.Fatalf("unexpected top result: %+v", response.Hybrid[0])
	}

	listResult := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpList, Path: path, DB: dbPath, Types: []string{"Concept"},
	}))
	listResults, ok := listResult.([]contractv1.ListResult)
	if !ok {
		t.Fatalf("expected []ListResult, got %T", listResult)
	}
	if len(listResults) != 3 {
		t.Fatalf("expected 3 concepts, got %d", len(listResults))
	}

	showResult := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpShow, Path: path, DB: dbPath, Target: "concepts/okf-bundle",
	}))
	show, ok := showResult.(*contractv1.ShowResult)
	if !ok {
		t.Fatalf("expected *ShowResult, got %T", showResult)
	}
	if show.ID != "concepts/okf-bundle" {
		t.Fatalf("unexpected show id: %s", show.ID)
	}

	backlinksResult := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpBacklinks, Path: path, DB: dbPath, Target: "concepts/search-index",
	}))
	backlinks, ok := backlinksResult.(*contractv1.BacklinksResult)
	if !ok {
		t.Fatalf("expected *BacklinksResult, got %T", backlinksResult)
	}
	if len(backlinks.Backlinks) != 1 {
		t.Fatalf("expected 1 backlink, got %d", len(backlinks.Backlinks))
	}

	pathResult := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpPath, Path: path, DB: dbPath, From: "concepts/okf-bundle", To: "tables/users",
	}))
	route, ok := pathResult.(*contractv1.PathResult)
	if !ok {
		t.Fatalf("expected *PathResult, got %T", pathResult)
	}
	if len(route.Path) != 2 {
		t.Fatalf("expected 2 hops, got %v", route.Path)
	}
}

func TestOperationErrors(t *testing.T) {
	exec, dbPath := indexedExecutor(t, fixture())
	ctx := context.Background()
	path := fixture()

	if err := failureResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpShow, Path: path, DB: dbPath, Target: "missing",
	})); err.Code != contractv1.ErrConceptNotFound {
		t.Fatalf("expected CONCEPT_NOT_FOUND, got %s", err.Code)
	}

	if err := failureResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpPath, Path: path, DB: dbPath, From: "concepts/okf-bundle", To: "concepts/missing-type",
	})); err.Code != contractv1.ErrPathNotFound {
		t.Fatalf("expected PATH_NOT_FOUND, got %s", err.Code)
	}

	if err := failureResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpParse,
	})); err.Code != contractv1.ErrInvalidRequest {
		t.Fatalf("expected INVALID_REQUEST, got %s", err.Code)
	}

	if err := failureResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OperationName("nope"), Path: path, DB: dbPath,
	})); err.Code != contractv1.ErrInvalidRequest {
		t.Fatalf("expected INVALID_REQUEST, got %s", err.Code)
	}

	if err := failureResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpParse, Path: filepath.Join("..", "does-not-exist"), DB: dbPath,
	})); err.Code != contractv1.ErrBundleNotIndexed {
		t.Fatalf("expected BUNDLE_NOT_INDEXED, got %s", err.Code)
	}
}

func TestMissingDatabaseFailsReads(t *testing.T) {
	exec := executor()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "missing.db")
	requests := []contractv1.OperationRequest{
		{Op: contractv1.OpParse, Path: fixture(), DB: dbPath},
		{Op: contractv1.OpSearch, Path: fixture(), DB: dbPath, Query: "graph"},
		{Op: contractv1.OpShow, Path: fixture(), DB: dbPath, Target: "concepts/okf-bundle"},
	}
	for _, request := range requests {
		failure := failureResult(t, exec.Execute(ctx, request))
		if failure.Code != contractv1.ErrInvalidRequest {
			t.Fatalf("%s: expected INVALID_REQUEST, got %s", request.Op, failure.Code)
		}
		if !strings.Contains(failure.Message, "database does not exist") {
			t.Fatalf("%s: unexpected message %q", request.Op, failure.Message)
		}
		if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
			t.Fatalf("%s: read created database: %v", request.Op, err)
		}
	}
}

func TestNoDBFieldDoesNotSelectInMemoryMode(t *testing.T) {
	ctx := context.Background()
	exec, dbPath := indexedExecutor(t, fixture())

	result := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		NoDB: true, Op: contractv1.OpParse, Path: fixture(), DB: dbPath,
	}))
	bundle, ok := result.(*contractv1.Bundle)
	if !ok || len(bundle.Concepts) != 5 {
		t.Fatalf("expected indexed bundle, got %T %+v", result, result)
	}

	missing := failureResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		NoDB: true, Op: contractv1.OpParse, Path: fixture(),
		DB: filepath.Join(t.TempDir(), "missing.db"),
	}))
	if missing.Code != contractv1.ErrInvalidRequest {
		t.Fatalf("expected INVALID_REQUEST without a database, got %s", missing.Code)
	}
}

func TestSearchIndexUnavailableReturnsRebuildHint(t *testing.T) {
	ctx := context.Background()
	exec, dbPath := indexedExecutor(t, fixture())
	raw, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec("DELETE FROM search_tokens"); err != nil {
		raw.Close()
		t.Fatal(err)
	}
	raw.Close()

	searchFailure := failureResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpSearch, Path: fixture(), DB: dbPath, Query: "graph", Mode: contractv1.SearchFuzzy,
	}))
	if searchFailure.Code != contractv1.ErrInvalidRequest || !strings.Contains(searchFailure.Message, "weave rebuild") {
		t.Fatalf("unexpected search failure: %+v", searchFailure)
	}

	explainFailure := failureResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpExplain, Path: fixture(), DB: dbPath, Query: "graph", Mode: contractv1.SearchHybrid,
	}))
	if explainFailure.Code != contractv1.ErrInvalidRequest || !strings.Contains(explainFailure.Message, "weave rebuild") {
		t.Fatalf("unexpected explain failure: %+v", explainFailure)
	}
}

func TestVersion(t *testing.T) {
	result := successResult(t, executor().Execute(context.Background(), contractv1.OperationRequest{
		Op: contractv1.OpVersion,
	}))
	version, ok := result.(contractv1.VersionInfo)
	if !ok {
		t.Fatalf("expected VersionInfo, got %T", result)
	}
	if version.Contract != operations.ContractVersion {
		t.Fatalf("unexpected contract: %s", version.Contract)
	}
}
