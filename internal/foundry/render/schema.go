package render

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/auth"
	"github.com/conductor-oss/conductor-cli/internal/foundry/buildinfo"
	"github.com/conductor-oss/conductor-cli/internal/foundry/config"
	"github.com/conductor-oss/conductor-cli/internal/foundry/core"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
)

// Each public result has a fixed projection and a declared expansion path.
// No data-dependent columns or nested key/value fallback are permitted.
type column struct{ header, path string }
type schema struct {
	columns []column
	expand  string
}

var identityColumns = []column{{"SOURCE", "source"}, {"ISSUER", "issuer"}, {"KEY ID", "keyId"}, {"SUBJECT", "subject"}, {"STATUS", "status"}, {"EXPIRES", "expiresAt"}, {"RENEWAL AVAILABLE", "renewalAvailable"}, {"PROBLEM", "problem"}}
var sandboxColumns = []column{{"IDENTIFIER", "identifier"}, {"ID", "id"}, {"DEPLOYMENT STATUS", "state"}, {"RUN STATUS", "latestRun.state"}, {"RUN ACTION", "latestRun.action"}, {"RUN ID", "latestRun.runId"}, {"WORKSPACE", "workspace"}, {"KIND", "kind"}, {"CREATED", "createdAt"}}
var runColumns = []column{{"RUN ID", "runId"}, {"RUN ACTION", "action"}, {"RUN STATUS", "state"}, {"RESOURCE ID", "subject.id"}, {"RESOURCE KIND", "subject.kind"}, {"CREATED", "createdAt"}, {"COMPLETED", "completedAt"}, {"PHASE", "progress.phase"}, {"MESSAGE", "progress.message"}, {"ERROR CODE", "error.code"}, {"ERROR", "error.message"}}
var stageColumns = []column{{"STAGE ID", "stageId"}, {"STAGE ACTION", "action"}, {"STAGE STATUS", "state"}, {"STAGE CREATED", "createdAt"}, {"STAGE COMPLETED", "completedAt"}, {"STAGE ERROR CODE", "error.code"}, {"STAGE ERROR", "error.message"}}
var receiptColumns = []column{{"IDENTIFIER", "identifier"}, {"ID", "id"}, {"RUN ID", "runId"}, {"RUN STATUS", "state"}}

func prefixed(columns []column, prefix string) []column {
	out := make([]column, len(columns))
	for i, c := range columns {
		out[i] = column{c.header, prefix + c.path}
	}
	return out
}
func joined(groups ...[]column) []column {
	var out []column
	for _, group := range groups {
		out = append(out, group...)
	}
	return out
}
func schemaFor(value any, m Mode) (schema, error) {
	switch value.(type) {
	case config.Setting:
		columns := []column{{"KEY", "key"}, {"VALUE", "value"}}
		if m.ShowOrigin {
			columns = append(columns, column{"ORIGIN", "origin"})
		}
		return schema{columns: columns}, nil
	case auth.Identity:
		return schema{columns: joined(identityColumns, []column{{"KIND", "access.kind"}, {"TENANT", "access.tenantId"}, {"TENANT ADMIN", "access.tenantAdmin"}, {"MANAGE FOUNDRY ADMINS", "access.canManageFoundryAdmins"}, {"MANAGE API KEYS", "access.canManageApiKeys"}, {"MANAGE WORKSPACES", "access.canManageWorkspaces"}, {"MANAGE PROFILES", "access.canManageProfiles"}})}, nil
	case auth.Listing:
		return schema{columns: joined(identityColumns, []column{{"SELECTED", "selected"}})}, nil
	case auth.LogoutResult:
		return schema{prefixed(identityColumns, "removed."), "removed"}, nil
	case core.Sandbox:
		if m.WithoutResources {
			return schema{columns: sandboxColumns}, nil
		}
		return schema{joined(sandboxColumns[:3], []column{{"RESOURCE", "resources.name"}, {"RESOURCE TYPE", "resources.kind"}, {"RESOURCE STATUS", "resources.state"}, {"RESOURCE LIST", "resourcesStatus"}}, sandboxColumns[3:]), "resources"}, nil
	case core.Detail:
		return schema{joined(prefixed(sandboxColumns[:3], "sandbox."), prefixed(runColumns, "runs."), prefixed(stageColumns, "runs.stages.")), "runs.stages"}, nil
	case core.Status:
		return schema{columns: joined(prefixed(sandboxColumns[:3], "sandbox."), prefixed([]column{{"RUN ID", "runId"}, {"RUN ACTION", "action"}, {"RUN STATUS", "state"}, {"RUN CREATED", "createdAt"}, {"RUN UPDATED", "updatedAt"}}, "latestRun."))}, nil
	case core.RuntimeApplied:
		return receiptSchema([]column{{"CONFIGURATION STATUS", "run.runtimeConfiguration.applicationState"}, {"ROLLOUT STATUS", "run.runtimeConfiguration.rolloutState"}}), nil
	case core.Accepted:
		return receiptSchema(nil), nil
	case core.Created:
		return receiptSchema([]column{{"ARTIFACT ID", "image.artifactId"}, {"IMAGE", "image.imageRef"}, {"DIGEST", "image.digest"}}), nil
	default:
		return secondarySchema(value)
	}
}
func secondarySchema(value any) (schema, error) {
	switch value.(type) {
	case warningResult:
		return schema{columns: []column{{"WARNING", "warning"}}}, nil
	case errorResult:
		return schema{columns: []column{{"ERROR", "error.message"}, {"CODE", "error.code"}, {"TRACE ID", "error.traceId"}, {"HINT", "error.hint"}}}, nil
	case buildinfo.Info:
		return schema{columns: []column{{"VERSION", "version"}, {"GIT COMMIT", "commit"}, {"BUILD TIME", "buildTime"}, {"GO VERSION", "goVersion"}, {"PLATFORM", "platform"}}}, nil
	case foundry.Workspace:
		return schema{columns: []column{{"NAME", "name"}, {"ID", "id"}, {"STATE", "state"}, {"DESTINATION", "destinationName"}}}, nil
	case core.UploadedArtifact:
		return schema{columns: []column{{"UPLOAD ID", "uploadId"}, {"FILE NAME", "fileName"}, {"SIZE BYTES", "sizeBytes"}, {"SHA256", "sha256"}}}, nil
	case core.Version:
		return schema{columns: []column{{"VERSION", "version"}, {"ACTIVE", "active"}, {"ARTIFACT", "artifact"}, {"IMAGE", "imageReference"}, {"CREATED", "createdAt"}}}, nil
	case core.Snapshot:
		return schema{columns: []column{{"NAME", "name"}, {"CREATED", "createdAt"}}}, nil
	case core.SnapshotTaken:
		return receiptSchema([]column{{"SNAPSHOT", "snapshot.name"}, {"CREATED", "snapshot.createdAt"}}), nil
	case foundry.Run:
		return schema{joined(runColumns, prefixed(stageColumns, "stages.")), "stages"}, nil
	case foundry.Accepted:
		return schema{columns: []column{{"RUN ID", "runId"}, {"RUN STATUS", "state"}, {"RESOURCE ID", "subject.id"}, {"RESOURCE KIND", "subject.kind"}}}, nil
	default:
		return schema{}, fmt.Errorf("no output schema for %T", value)
	}
}
func receiptSchema(extra []column) schema {
	return schema{joined(receiptColumns, extra, []column{{"RUN ACTION", "run.action"}, {"PHASE", "run.progress.phase"}}, prefixed(stageColumns, "run.stages.")), "run.stages"}
}

func publicValue(value any) (any, error) {
	data, err := json.Marshal(secondPrecision(value))
	if err != nil {
		return nil, err
	}
	var object any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	err = decoder.Decode(&object)
	return object, err
}

func resultRows(value any, m Mode) ([]string, [][]string, error) {
	if tags, ok := value.(map[string]string); ok {
		return tagRows(tags)
	}
	v := reflect.ValueOf(value)
	if v.Kind() == reflect.Slice {
		if v.Type().Elem().Kind() == reflect.Interface {
			return batchRows(v, m)
		}
		sample := reflect.Zero(v.Type().Elem()).Interface()
		spec, err := schemaFor(sample, m)
		if err != nil {
			return nil, nil, err
		}
		return project(value, spec, m)
	}
	spec, err := schemaFor(value, m)
	if err != nil {
		return nil, nil, err
	}
	return project(value, spec, m)
}
func batchRows(v reflect.Value, m Mode) ([]string, [][]string, error) {
	var headers []string
	rows := [][]string{}
	for i := range v.Len() {
		h, r, err := resultRows(v.Index(i).Interface(), m)
		if err != nil {
			return nil, nil, err
		}
		if headers != nil && !slices.Equal(headers, h) {
			return nil, nil, errors.New("inconsistent batch output schemas")
		}
		headers = h
		rows = append(rows, r...)
	}
	return headers, rows, nil
}
func tagRows(tags map[string]string) ([]string, [][]string, error) {
	rows := [][]string{}
	for _, key := range slices.Sorted(maps.Keys(tags)) {
		rows = append(rows, []string{key, tags[key]})
	}
	return []string{"KEY", "VALUE"}, rows, nil
}
func project(value any, spec schema, m Mode) ([]string, [][]string, error) {
	object, err := publicValue(value)
	if err != nil {
		return nil, nil, err
	}
	items, ok := object.([]any)
	if !ok {
		items = []any{object}
	}
	headers := make([]string, len(spec.columns))
	for i, c := range spec.columns {
		headers[i] = c.header
	}
	rows := [][]string{}
	for _, item := range items {
		for _, row := range expand(item, strings.Split(spec.expand, ".")) {
			cells := make([]string, len(spec.columns))
			for i, c := range spec.columns {
				cells[i] = displayCell(at(row, c.path), c.path, m)
			}
			rows = append(rows, cells)
		}
	}
	return headers, rows, nil
}
func displayCell(value any, path string, m Mode) string {
	if m.CSV {
		return cell(value)
	}
	if path == "error.code" || path == "error.traceId" {
		return Safe(cell(value), true)
	}
	name := path[strings.LastIndexByte(path, '.')+1:]
	switch name {
	case "createdAt", "updatedAt", "completedAt", "deadlineAt", "startedAt", "expiresAt":
		if raw, ok := value.(string); ok {
			if stamp, err := time.Parse(time.RFC3339, raw); err == nil {
				return stamp.Round(time.Second).In(m.location()).Format(time.RFC3339)
			}
		}
	}
	return cell(value)
}
func at(value any, path string) any {
	for key := range strings.SplitSeq(path, ".") {
		object, ok := value.(map[string]any)
		if !ok {
			return nil
		}
		value = object[key]
	}
	return value
}
func cell(value any) string {
	if value == nil || value == "" {
		return "-"
	}
	return fmt.Sprint(value)
}

// Expand a single declared relationship chain with left-join semantics. Empty
// children retain their parent; sibling arrays never form a Cartesian product.
func expand(value any, path []string) []any {
	if items, ok := value.([]any); ok {
		if len(items) == 0 {
			return []any{nil}
		}
		var out []any
		for _, item := range items {
			out = append(out, expand(item, path)...)
		}
		return out
	}
	if len(path) == 0 || path[0] == "" {
		return []any{value}
	}
	object, ok := value.(map[string]any)
	if !ok {
		return []any{value}
	}
	var out []any
	for _, child := range expand(object[path[0]], path[1:]) {
		row := maps.Clone(object)
		row[path[0]] = child
		out = append(out, row)
	}
	return out
}
