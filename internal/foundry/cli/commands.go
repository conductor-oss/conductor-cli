package cli

import (
	"context"
	"errors"
	"math"
	"slices"
	"syscall"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/core"
	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/ordering"
	"github.com/conductor-oss/conductor-cli/internal/foundry/render"
	"github.com/spf13/cobra"
)

type request struct {
	ingress, ingressSet                             bool
	ingressPort                                     int
	identifier, archive, name, snapshotName, status string
	workerAuth, sortBy                              string
	sort                                            *ordering.Order
	tags, taskDefNames                              []string
	version, replicas                               uint32
	wait, ignoreCase, withoutResources              bool
	timeout                                         time.Duration
}

func (r request) selector() core.Selector {
	return core.Selector{Name: r.name, ID: r.identifier}
}

func (r request) policy() core.WaitPolicy {
	return core.WaitPolicy{Enabled: r.wait, Timeout: r.timeout}
}

type commandSpec struct {
	name, description string
	flags             []string
	collection, batch bool
	run               func(context.Context, *core.Service, request) (any, error)
}

var commands = []commandSpec{
	{"create", "Deploy a project ZIP", []string{"creation-name", "archive", "task-def-names", "worker-auth", "ingress", "wait", "tag"}, false, false, nil},
	{"update", "Replace a sandbox's artifact", []string{"identifier", "archive", "wait"}, false, false, nil},
	{"get", "Show sandbox details", []string{"identifier", "version"}, false, true, get},
	{"list", "List sandboxes by name or status", []string{"pattern", "ignore-case", "status", "tag", "without-resources"}, true, false, list},
	{"delete", "Delete a sandbox", []string{"identifier", "wait"}, false, true, deleteSandbox},
	{"start", "Start a sandbox", []string{"identifier", "wait"}, false, true, start},
	{"stop", "Stop a sandbox", []string{"identifier", "wait"}, false, true, stop},
	{"scale", "Set the replica count", []string{"identifier", "replicas", "wait"}, false, true, scale},
	{"status", "Show observed state and the latest run", []string{"identifier"}, false, true, status},
	{"take-snapshot", "Save a named snapshot", []string{"identifier", "optional-snapshot-name", "wait"}, false, false, takeSnapshot},
	{"resume-snapshot", "Restore a named snapshot", []string{"identifier", "snapshot-name", "wait"}, false, false, resumeSnapshot},
	{"list-snapshots", "List snapshots", []string{"identifier"}, true, false, snapshots},
	{"list-versions", "List artifact versions", []string{"identifier"}, true, false, versions},
	{"rollback", "Activate an artifact version", []string{"identifier", "required-version", "wait"}, false, false, rollback},
	{"add-tag", "Merge key=value tags", []string{"identifier", "values"}, false, false, addTags},
	{"delete-tag", "Remove tag keys", []string{"identifier", "values"}, false, false, deleteTags},
	{"list-tags", "Show tags", []string{"identifier"}, false, false, listTags},
	{"upload", "Upload a project ZIP without deploying", []string{"archive"}, false, false, nil},
}

func (a *app) operationCommand(spec commandSpec) *cobra.Command {
	r := request{timeout: 10 * time.Minute}
	cmd := &cobra.Command{Use: spec.name, Short: spec.description, Args: cobra.NoArgs}
	operationHelp(cmd, spec.name)
	if spec.collection {
		addSortFlag(cmd, sortSample(spec.name), &r.sortBy)
	}
	for _, flag := range spec.flags {
		addFlag(cmd, &r, flag)
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		r.ingressSet = cmd.Flags().Changed("ingress")
		if cmd.Flags().Lookup("run-timeout") != nil {
			if err := resolveDuration(cmd.Flags().Changed("run-timeout"), a.env, "FOUNDRY_RUN_TIMEOUT", &r.timeout); err != nil {
				return err
			}
		}
		if slices.Contains(spec.flags, "values") {
			r.tags = args
		}
		if err := a.validateRequest(cmd, spec, r); err != nil {
			return err
		}
		order, err := resolveSort(cmd, sortSample(spec.name), r.sortBy)
		if err != nil {
			return err
		}
		r.sort = order
		if err := a.prepare(cmd); err != nil {
			return err
		}
		defer a.service.API.CloseIdleConnections()
		if err := a.execute(cmd.Context(), spec, r); err != nil {
			if isOperational(err) || errors.Is(err, syscall.EPIPE) {
				return err
			}
			return fault.From(err)
		}
		return nil
	}
	return cmd
}

func operationHelp(cmd *cobra.Command, name string) {
	switch name {
	case "create":
		cmd.Long = `Upload a project ZIP, prepare an Artifact, and create a sandbox in an existing
workspace. Defaults to an HTTP TOOL. --worker-auth managed creates a Conductor
WORKER and requires --task-def-names. Waits for artifact preparation, then
returns after deployment acceptance. Use --wait to wait for deployment completion.

See conductor-deployments-artifacts(7) for packaging and worker authentication, and
conductor-deployments-configuration(7) for workspace selection and login.`
		cmd.Example = "  conductor deployments create --name demo --archive app.zip --target default\n  conductor deployments create --name worker --archive worker.zip --target default --worker-auth managed --task-def-names hello_task"
	case "upload":
		cmd.Long = `Upload a project ZIP without preparing or deploying it. Returns the upload ID,
file name, size, and SHA-256. Select a workspace; selection is optional when
only one workspace is accessible.

See conductor-deployments-artifacts(7) for packaging and conductor-deployments-configuration(7) for workspace selection.`
		cmd.Example = "  conductor deployments artifact upload --archive app.zip --target default --json"
	case "update":
		cmd.Long = "Replacing a sandbox's artifact is not yet supported by Foundry.\n\nSee conductor-deployments-artifacts(7) for packaging and deployment."
	case "list":
		cmd.Long = `List accessible sandboxes across all pages and workspaces. Tables show one row
per observed pod or VM; --without-resources gives one row per sandbox.
Use --target to select a workspace.

See conductor-deployments-configuration(7) for filtering, resource status, and output formats.
For authentication setup, run conductor deployments login --help.`
		cmd.Example = "  conductor deployments list --foundry-url " + foundryurl.Example().String()
	case "status":
		cmd.Use = "status (--name NAME | --identifier UUID)"
		cmd.Long = "Show one sandbox's observed state and latest run. Supply --name NAME or --identifier UUID; use conductor deployments list to find it. Use --foundry-url or FOUNDRY_URL to select the endpoint. For authentication setup, run conductor deployments login --help."
		cmd.Example = "  conductor deployments status --name my-app --foundry-url " + foundryurl.Example().String()
	}
}

func addFlag(cmd *cobra.Command, r *request, name string) {
	f := cmd.Flags()
	switch name {
	case "identifier":
		f.StringVarP(&r.identifier, "identifier", "i", "", "Sandbox UUID; - reads UUIDs from stdin")
		f.StringVarP(&r.name, "name", "n", "", "Sandbox name; - reads names from stdin")
		cmd.MarkFlagsOneRequired("name", "identifier")
		cmd.MarkFlagsMutuallyExclusive("name", "identifier")
	case "creation-name":
		f.StringVarP(&r.name, "name", "n", "", "New sandbox name")
		_ = cmd.MarkFlagRequired("name")
	case "pattern", "ignore-case", "status", "without-resources":
		addListFlag(cmd, r, name)
	case "archive", "task-def-names", "worker-auth", "ingress", "wait":
		addDeploymentFlag(cmd, r, name)
	case "replicas":
		f.Uint32VarP(&r.replicas, "replicas", "r", 0, "Replica count (1-2147483647)")
		_ = cmd.MarkFlagRequired("replicas")
	case "tag":
		f.StringArrayVar(&r.tags, "tag", nil, "Filter or apply key=value tag (repeatable)")
	case "version":
		f.Uint32Var(&r.version, "version", 0, "Artifact version")
	case "required-version":
		f.Uint32Var(&r.version, "version", 0, "Artifact version")
		_ = cmd.MarkFlagRequired("version")
	case "snapshot-name":
		f.StringVar(&r.snapshotName, "snapshot-name", "", "Snapshot name")
		_ = cmd.MarkFlagRequired("snapshot-name")
	case "optional-snapshot-name":
		f.StringVar(&r.snapshotName, "snapshot-name", "", "Snapshot name (server-generated if omitted)")
	case "values":
		cmd.Use += " VALUE..."
		cmd.Args = cobra.MinimumNArgs(1)
	}
}

func addListFlag(cmd *cobra.Command, r *request, name string) {
	f := cmd.Flags()
	switch name {
	case "pattern":
		f.StringVarP(&r.name, "name", "n", "", "Sandbox name or glob (* and ?); quote patterns to prevent shell expansion")
	case "without-resources":
		f.BoolVar(&r.withoutResources, "without-resources", false, "Omit pods and VMs; show one row per sandbox")
	case "ignore-case":
		f.BoolVar(&r.ignoreCase, "ignore-case", false, "Match names without regard to case")
	case "status":
		f.StringVar(&r.status, "status", "", "Observed deployment state, such as READY or FAILED")
		_ = cmd.RegisterFlagCompletionFunc("status", cobra.FixedCompletions([]string{"PROVISIONING", "READY", "DEGRADED", "UPDATING", "STOPPING", "STOPPED", "STARTING", "DELETING", "FAILED", "UNKNOWN"}, cobra.ShellCompDirectiveNoFileComp))
	}
}

func addDeploymentFlag(cmd *cobra.Command, r *request, name string) {
	f := cmd.Flags()
	switch name {
	case "ingress":
		f.BoolVar(&r.ingress, "ingress", false, "Enable public HTTP access without Foundry authentication; false vetoes build-spec ingress; omission uses the build spec")
		f.IntVar(&r.ingressPort, "ingress-port", 8080, "HTTP application port for --ingress (1-65535); build-spec ingress takes precedence")
	case "archive":
		f.StringVarP(&r.archive, "archive", "a", "app.zip", "Project ZIP path; - reads stdin")
		_ = cmd.RegisterFlagCompletionFunc("archive", completePath(cobra.ShellCompDirectiveDefault))
	case "task-def-names":
		f.StringSliceVar(&r.taskDefNames, "task-def-names", nil, "Task definition names served by the worker (required with --worker-auth managed; comma-separated or repeatable)")
	case "worker-auth":
		f.StringVar(&r.workerAuth, "worker-auth", "none", "Deployment mode: none (HTTP tool) or managed (Conductor worker)")
		_ = cmd.RegisterFlagCompletionFunc("worker-auth", cobra.FixedCompletions([]string{"managed", "none"}, cobra.ShellCompDirectiveNoFileComp))
	case "wait":
		f.BoolVar(&r.wait, "wait", false, "Wait for the operation to complete")
		f.DurationVar(&r.timeout, "run-timeout", 10*time.Minute, "Maximum time to wait for each Foundry Run")
	}
}

func (a *app) validateRequest(cmd *cobra.Command, spec commandSpec, r request) error {
	if err := a.validateOutput(spec.collection); err != nil {
		return err
	}
	if r.timeout <= 0 {
		return fault.New(2, "timeout must be greater than zero")
	}
	if cmd.Flags().Changed("version") && r.version == 0 {
		return fault.New(2, "version must be greater than zero")
	}
	if spec.name == "resume-snapshot" && r.snapshotName == "" {
		return fault.New(2, "snapshot-name must not be empty")
	}
	if err := validateStdin(spec, r); err != nil {
		return err
	}
	if err := validateInputs(cmd, spec, r); err != nil {
		return err
	}
	if spec.name == "delete" && !a.yes {
		return a.requireInteractive(r.selector().String())
	}
	return nil
}
func validateStdin(spec commandSpec, r request) error {
	count := 0
	for _, value := range append([]string{r.identifier, r.name, r.archive}, r.tags...) {
		if value == "-" {
			count++
		}
	}
	if count > 1 {
		return fault.New(2, "at most one argument may read from stdin (-)")
	}
	if (r.identifier == "-" || r.name == "-") && !spec.batch {
		return fault.New(2, "--name - and --identifier - are supported only for get, delete, start, stop, scale, and status")
	}
	return nil
}
func validateInputs(cmd *cobra.Command, spec commandSpec, r request) error {
	if spec.name == "scale" && (r.replicas == 0 || r.replicas > math.MaxInt32) {
		return fault.New(2, "replicas must be between 1 and 2147483647; use stop to stop a sandbox")
	}
	if err := validateSelector(cmd, spec, r); err != nil {
		return err
	}
	if spec.name == "create" {
		if err := validateCreate(cmd, r); err != nil {
			return err
		}
	}
	if slices.Contains(spec.flags, "archive") && r.archive == "" {
		return fault.New(2, "archive must not be empty")
	}
	if slices.Contains(spec.flags, "tag") {
		_, err := core.ParseTags(r.tags)
		return err
	}
	return nil
}

func validateCreate(cmd *cobra.Command, r request) error {
	if err := validateIngress(cmd, r); err != nil {
		return err
	}
	if err := core.ValidateWorkerAuth(r.workerAuth); err != nil {
		return err
	}
	if cmd.Flags().Changed("task-def-names") && len(r.taskDefNames) == 0 {
		return fault.New(2, "--task-def-names must not be empty")
	}
	return core.ValidateTaskDefNames(r.taskDefNames, r.workerAuth)
}

func validateIngress(cmd *cobra.Command, r request) error {
	if cmd.Flags().Changed("ingress-port") && (!cmd.Flags().Changed("ingress") || !r.ingress) {
		return fault.New(2, "--ingress-port requires --ingress")
	}
	if r.ingress && (r.ingressPort < 1 || r.ingressPort > 65535) {
		return fault.New(2, "--ingress-port must be between 1 and 65535")
	}
	return nil
}

func validateSelector(cmd *cobra.Command, spec commandSpec, r request) error {
	if cmd.Flags().Changed("identifier") && r.identifier == "" {
		return fault.New(2, "--identifier must be a UUID; use --name for a sandbox name")
	}
	if spec.name == "create" {
		return core.ValidateName(r.name)
	}
	if slices.Contains(spec.flags, "identifier") && r.selector().String() != "-" {
		return r.selector().Validate()
	}
	return nil
}

func (a *app) execute(ctx context.Context, spec commandSpec, r request) error {
	if r.selector().String() == "-" {
		return a.batch(ctx, spec, r)
	}
	if slices.Contains(spec.flags, "values") {
		values, err := readValues(ctx, a.streams.In, r.tags)
		if err != nil {
			return err
		}
		r.tags = values
	}
	var value any
	var err error
	if spec.name == "delete" && !a.yes {
		value, err = a.confirmDelete(ctx, r)
	} else {
		value, err = a.invoke(ctx, spec, r)
	}
	if err != nil || value == nil {
		return err
	}
	if err := r.sort.Apply(value); err != nil {
		return err
	}
	a.progress.complete()
	mode := a.mode
	mode.WithoutResources = r.withoutResources
	return render.Result(a.streams.Out, value, mode)
}
func (a *app) invoke(ctx context.Context, spec commandSpec, r request) (any, error) {
	source := core.ArchiveSource{Path: r.archive}
	if r.archive == "-" {
		source = core.ArchiveSource{Reader: cancelReader{ctx: ctx, reader: a.streams.In}, FileName: "stdin.zip"}
	}
	req := core.DeployRequest{Name: r.name, Selector: r.selector(), Source: source, Wait: r.policy()}
	switch spec.name {
	case "upload":
		return a.service.Upload(ctx, source)
	case "create":
		tags, err := core.ParseTags(r.tags)
		if err != nil {
			return nil, err
		}
		req.Tags = tags
		req.WorkerAuth = r.workerAuth
		req.TaskDefNames = r.taskDefNames
		if r.ingressSet {
			req.Ingress = &foundry.IngressOptions{Enabled: r.ingress}
			if r.ingress {
				req.Ingress.Port = r.ingressPort
			}
		}
		return a.service.Create(ctx, req)
	case "update":
		return a.service.Update(ctx, req)
	default:
		return spec.run(ctx, a.service, r)
	}
}

func get(ctx context.Context, s *core.Service, r request) (any, error) {
	return s.Get(ctx, r.selector(), r.version)
}
func list(ctx context.Context, s *core.Service, r request) (any, error) {
	tags, err := core.ParseTags(r.tags)
	if err != nil {
		return nil, err
	}
	return s.List(ctx, core.ListRequest{Name: r.name, IgnoreCase: r.ignoreCase, Tags: tags, Status: r.status, WithoutResources: r.withoutResources})
}
func deleteSandbox(ctx context.Context, s *core.Service, r request) (any, error) {
	return s.Delete(ctx, r.selector(), r.policy())
}
func start(ctx context.Context, s *core.Service, r request) (any, error) {
	return s.Start(ctx, r.selector(), r.policy())
}
func stop(ctx context.Context, s *core.Service, r request) (any, error) {
	return s.Stop(ctx, r.selector(), r.policy())
}
func scale(ctx context.Context, s *core.Service, r request) (any, error) {
	return s.Scale(ctx, r.selector(), r.replicas, r.policy())
}
func status(ctx context.Context, s *core.Service, r request) (any, error) {
	return s.Status(ctx, r.selector())
}
func takeSnapshot(ctx context.Context, s *core.Service, r request) (any, error) {
	return s.TakeSnapshot(ctx, r.selector(), r.snapshotName, r.policy())
}
func resumeSnapshot(ctx context.Context, s *core.Service, r request) (any, error) {
	return s.ResumeSnapshot(ctx, r.selector(), r.snapshotName, r.policy())
}
func snapshots(ctx context.Context, s *core.Service, r request) (any, error) {
	return s.Snapshots(ctx, r.selector())
}
func versions(ctx context.Context, s *core.Service, r request) (any, error) {
	return s.Versions(ctx, r.selector())
}
func rollback(ctx context.Context, s *core.Service, r request) (any, error) {
	return s.Rollback(ctx, r.selector(), r.version, r.policy())
}
func addTags(ctx context.Context, s *core.Service, r request) (any, error) {
	tags, err := core.ParseTags(r.tags)
	if err != nil {
		return nil, err
	}
	return s.AddTags(ctx, r.selector(), tags)
}
func deleteTags(ctx context.Context, s *core.Service, r request) (any, error) {
	return s.DeleteTags(ctx, r.selector(), r.tags)
}
func listTags(ctx context.Context, s *core.Service, r request) (any, error) {
	return s.Tags(ctx, r.selector())
}
