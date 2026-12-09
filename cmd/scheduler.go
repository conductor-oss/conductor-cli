/*
 * Copyright 2026 Conductor Authors.
 * <p>
 * Licensed under the Apache License, Version 2.0 (the "License"); you may not use this file except in compliance with
 * the License. You may obtain a copy of the License at
 * <p>
 * http://www.apache.org/licenses/LICENSE-2.0
 * <p>
 * Unless required by applicable law or agreed to in writing, software distributed under the License is distributed on
 * an "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied. See the License for the
 * specific language governing permissions and limitations under the License.
 */

package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/antihax/optional"
	"github.com/conductor-oss/conductor-cli/internal"
	"github.com/conductor-sdk/conductor-go/sdk/client"
	"github.com/conductor-sdk/conductor-go/sdk/model"
	log "github.com/sirupsen/logrus"
	"github.com/spf13/cobra"
)

var schedulerCmd = &cobra.Command{
	Use:     "schedule",
	Short:   "Schedule management",
	GroupID: "conductor",
}

var (
	// Schedule Management
	listSchedulerCmd = &cobra.Command{
		Use:          "list",
		Short:        "List Schedules",
		RunE:         listSchedules,
		SilenceUsage: true,
	}
	getSchedulerCmd = &cobra.Command{
		Use:          "get",
		Short:        "Get Schedule Details",
		RunE:         getSchedule,
		SilenceUsage: true,
		Example:      "get [schedule_name] [schedule_name] ...",
	}

	deleteSchedulerCmd = &cobra.Command{
		Use:          "delete",
		Short:        "Delete schedule",
		RunE:         deleteSchedule,
		SilenceUsage: true,
		Example:      "delete [schedule_name] [schedule_name] ...",
	}
	pauseSchedulerCmd = &cobra.Command{
		Use:          "pause",
		Short:        "Pause Schedule",
		RunE:         pauseSchedule,
		SilenceUsage: true,
		Example:      "pause [schedule_name] [schedule_name] ...",
	}
	resumeSchedulerCmd = &cobra.Command{
		Use:          "resume",
		Short:        "Resume Schedule",
		RunE:         resumeSchedule,
		SilenceUsage: true,
		Example:      "resume [schedule_name] [schedule_name] ...",
	}

	searchSchedulerCmd = &cobra.Command{
		Use:          "search",
		Short:        "Search for executions of the schedules",
		RunE:         searchScheduledExecutions,
		Example:      "search -w workflow_name -s status -c count",
		SilenceUsage: true,
	}

	createSchedulerCmd = &cobra.Command{
		Use:          "create",
		Short:        "Create a new schedule",
		Long:         "Create a schedule from a JSON file, stdin, or using flags",
		RunE:         createSchedule,
		SilenceUsage: true,
		Example: `  # Create from JSON file
  conductor schedule create schedule.json

  # Create using flags
  conductor schedule create -n my_schedule -c "0 0 * ? * *" -w hello_world

  # With input
  conductor schedule create -n daily_task -c "0 0 * ? * *" -w my_workflow -i '{"key":"value"}'

  # Create paused schedule
  conductor schedule create -n my_schedule -c "0 0 * ? * *" -w hello_world -p`,
	}

	updateSchedulerCmd = &cobra.Command{
		Use:          "update",
		Short:        "Update existing schedule",
		Long:         "Update a schedule from a JSON file, stdin, or using flags",
		RunE:         updateSchedule,
		SilenceUsage: true,
		Example: `  # Update from JSON file
  conductor schedule update schedule.json

  # Update using flags
  conductor schedule update -n my_schedule -c "0 0 12 ? * *" -w hello_world

  # Update with new input
  conductor schedule update -n my_schedule -c "0 0 * ? * *" -w my_workflow -i '{"updated":"data"}'`,
	}
)

func listSchedules(cmd *cobra.Command, args []string) error {
	schedulerClient := internal.GetSchedulerClient()
	var workflowNameOpt optional.String
	if len(args) == 1 {
		workflowNameOpt = optional.NewString(args[0])
	}
	options := client.SchedulerResourceApiGetAllSchedulesOpts{WorkflowName: workflowNameOpt}
	//nolint:bodyclose // The Conductor SDK consumes and closes the response body.
	schedules, _, err := schedulerClient.GetAllSchedules(context.Background(), &options)
	if err != nil {
		return parseSchedulerAPIError(err, "Failed to list schedules")
	}

	outputFormat, err := GetOutputFormat(cmd)
	if err != nil {
		return err
	}

	switch outputFormat {
	case OutputFormatJSON:
		data, err := json.MarshalIndent(schedules, "", "  ")
		if err != nil {
			return fmt.Errorf("error marshaling schedules: %w", err)
		}
		fmt.Println(string(data))
	case OutputFormatCSV:
		csvWriter := NewCSVWriter()
		csvWriter.WriteHeader("NAME", "CRON", "WORKFLOW", "STATUS", "CREATED TIME")
		for _, schedule := range schedules {
			status := "active"
			if schedule.Paused {
				status = "paused"
			}
			workflowName := schedule.StartWorkflowRequest.Name
			createdTime := ""
			if schedule.CreateTime > 0 {
				t := time.UnixMilli(schedule.CreateTime)
				createdTime = t.Format("2006-01-02 15:04:05")
			}
			csvWriter.WriteRow(
				schedule.Name,
				schedule.CronExpression,
				workflowName,
				status,
				createdTime,
			)
		}
		return csvWriter.Flush()
	default:
		// Print as table
		w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
		_, _ = fmt.Fprintln(w, "NAME\tCRON\tWORKFLOW\tSTATUS\tCREATED TIME")
		for _, schedule := range schedules {
			status := "active"
			if schedule.Paused {
				status = "paused"
			}
			workflowName := schedule.StartWorkflowRequest.Name

			// Format create time
			createdTime := "-"
			if schedule.CreateTime > 0 {
				t := time.UnixMilli(schedule.CreateTime)
				createdTime = t.Format("2006-01-02 15:04:05")
			}

			_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n",
				schedule.Name,
				schedule.CronExpression,
				workflowName,
				status,
				createdTime,
			)
		}
		return w.Flush()
	}

	return nil
}

func getSchedule(cmd *cobra.Command, args []string) error {
	schedulerClient := internal.GetSchedulerClient()
	if len(args) == 0 {
		return cmd.Usage()
	}

	for i := range args {
		//nolint:bodyclose // The Conductor SDK consumes and closes the response body.
		schedule, _, err := schedulerClient.GetSchedule(context.Background(), args[i])
		if err != nil {
			return parseSchedulerAPIError(err, fmt.Sprintf("Failed to get schedule '%s'", args[i]))
		}
		bytes, _ := json.MarshalIndent(schedule, "", "   ")
		fmt.Println(string(bytes))
	}
	return nil
}

func deleteSchedule(cmd *cobra.Command, args []string) error {
	schedulerClient := internal.GetSchedulerClient()
	if len(args) == 0 {
		return cmd.Usage()
	}

	for i := range args {
		name := args[i]

		// Confirm deletion
		if !confirmDeletion("schedule", name) {
			fmt.Printf("Skipping deletion of schedule '%s'\n", name)
			continue
		}

		//nolint:bodyclose // The Conductor SDK consumes and closes the response body.
		_, _, err := schedulerClient.DeleteSchedule(context.Background(), name)
		if err != nil {
			return parseSchedulerAPIError(err, fmt.Sprintf("Failed to delete schedule '%s'", name))
		}
		fmt.Printf("Schedule '%s' deleted successfully\n", name)
	}
	return nil
}

func pauseSchedule(cmd *cobra.Command, args []string) error {
	schedulerClient := internal.GetSchedulerClient()
	if len(args) == 0 {
		return cmd.Usage()
	}

	for i := range args {
		//nolint:bodyclose // The Conductor SDK consumes and closes the response body.
		_, _, err := schedulerClient.PauseSchedule(context.Background(), args[i])
		if err != nil {
			return parseSchedulerAPIError(err, fmt.Sprintf("Failed to pause schedule '%s'", args[i]))
		}
	}
	return nil
}

func resumeSchedule(cmd *cobra.Command, args []string) error {
	schedulerClient := internal.GetSchedulerClient()
	if len(args) == 0 {
		return cmd.Usage()
	}

	for i := range args {
		//nolint:bodyclose // The Conductor SDK consumes and closes the response body.
		_, _, err := schedulerClient.ResumeSchedule(context.Background(), args[i])
		if err != nil {
			return parseSchedulerAPIError(err, fmt.Sprintf("Failed to resume schedule '%s'", args[i]))
		}
	}
	return nil
}

func searchScheduledExecutions(cmd *cobra.Command, args []string) error {
	schedulerClient := internal.GetSchedulerClient()
	count, _ := cmd.Flags().GetInt32("count")
	if count > 1000 {
		log.Info("count exceeds max allowed 1000.  Will only show the first 1000 matching results")
		count = 1000
	}
	query := ""
	workflowName, _ := cmd.Flags().GetString("workflow")
	if workflowName != "" {
		query = query + " workflowType IN (" + workflowName + ") "
	}
	status, _ := cmd.Flags().GetString("status")
	if status != "" {
		if query != "" {
			query = query + " AND status IN (" + status + ") "
		} else {
			query = query + " status IN (" + status + ") "
		}
	}
	searchOpts := client.SchedulerSearchOpts{
		Start:    optional.NewInt32(0),
		Size:     optional.NewInt32(count),
		FreeText: optional.NewString("*"),
		Query:    optional.NewString(query),
		Sort:     optional.NewString("startTime:DESC"),
	}
	//nolint:bodyclose // The Conductor SDK consumes and closes the response body.
	results, _, err := schedulerClient.SearchV2(context.Background(), &searchOpts)
	if err != nil {
		return parseSchedulerAPIError(err, "Failed to search scheduled executions")
	}
	for _, item := range results.Results {
		execTime := time.UnixMilli(item.ExecutionTime).Format(time.UnixDate)
		fmt.Println(strings.Join([]string{item.State, item.WorkflowName, execTime, item.WorkflowId, item.Reason}, ","))
	}
	return nil
}

func createSchedule(cmd *cobra.Command, args []string) error {
	return createOrUpdateSchedule(false, cmd, args)
}

func updateSchedule(cmd *cobra.Command, args []string) error {
	return createOrUpdateSchedule(true, cmd, args)
}

//nolint:gocyclo // Three input modes and create/update validation need a separate refactor.
func createOrUpdateSchedule(update bool, cmd *cobra.Command, args []string) error {
	schedulerClient := internal.GetSchedulerClient()
	var request model.SaveScheduleRequest
	var err error

	// Check if using flags or file/stdin
	name, _ := cmd.Flags().GetString("name")
	cron, _ := cmd.Flags().GetString("cron")
	workflow, _ := cmd.Flags().GetString("workflow")

	// If flags are provided, use flag-based creation
	if name != "" || cron != "" || workflow != "" {
		// Validate required flags
		if name == "" {
			return errors.New("--name is required")
		}
		if cron == "" {
			return errors.New("--cron is required")
		}
		if workflow == "" {
			return errors.New("--workflow is required")
		}

		version, _ := cmd.Flags().GetInt32("version")
		inputJson, _ := cmd.Flags().GetString("input")
		paused, _ := cmd.Flags().GetBool("paused")

		var input map[string]any
		if inputJson != "" {
			err = json.Unmarshal([]byte(inputJson), &input)
			if err != nil {
				return fmt.Errorf("input string must be valid JSON: %w", err)
			}
		}

		workflowRequest := model.StartWorkflowRequest{
			Name:    workflow,
			Version: version,
			Input:   input,
		}
		request = model.SaveScheduleRequest{
			CronExpression:       cron,
			Name:                 name,
			StartWorkflowRequest: &workflowRequest,
			Paused:               paused,
		}
	} else {
		// File or stdin based creation
		var bytes []byte

		if len(args) == 1 {
			file := args[0]
			// #nosec G304 -- The CLI reads a file selected by the local user.
			bytes, err = os.ReadFile(file)
			if err != nil {
				return err
			}
		} else {
			// Check if stdin has data available
			var stat os.FileInfo
			stat, err = os.Stdin.Stat()
			if err != nil {
				return fmt.Errorf("error checking stdin: %w", err)
			}

			// If running interactively (no pipe/redirect), show usage
			if (stat.Mode() & os.ModeCharDevice) != 0 {
				return cmd.Usage()
			}

			bytes = read()
			if len(bytes) == 0 {
				return errors.New("no schedule data received from stdin")
			}
		}
		err = json.Unmarshal(bytes, &request)
		if err != nil {
			return fmt.Errorf("failed to parse schedule JSON: %w", err)
		}
	}
	// Check if a schedule with this name already exists. OSS Conductor returns
	// 200 with an empty body when the schedule does not exist; Orkes returns 404.
	// Treat both as "does not exist".
	var exists bool
	//nolint:bodyclose // The Conductor SDK consumes and closes the response body.
	existing, _, err := schedulerClient.GetSchedule(context.Background(), request.Name)
	if err != nil {
		var swaggerErr client.GenericSwaggerError
		if errors.As(err, &swaggerErr) && swaggerErr.StatusCode() == 404 {
			exists = false
		} else {
			return parseSchedulerAPIError(err, fmt.Sprintf("Failed to look up schedule '%s'", request.Name))
		}
	} else {
		exists = existing.Name != ""
	}

	if update && !exists {
		return errors.New("no such schedule by name " + request.Name)
	}
	if !update && exists {
		return errors.New("a schedule already exists by this name " + request.Name + ". " +
			"(hint: use update command to update the existing schedule) ")
	}
	//nolint:bodyclose // The Conductor SDK consumes and closes the response body.
	_, _, err = schedulerClient.SaveSchedule(context.Background(), request)
	if err != nil {
		return parseSchedulerAPIError(err, fmt.Sprintf("Failed to save schedule '%s'", request.Name))
	}
	return nil
}

func init() {
	rootCmd.AddCommand(schedulerCmd)

	listSchedulerCmd.Flags().BoolP("json", "j", false, "Output as JSON")
	listSchedulerCmd.Flags().Bool("csv", false, "Output as CSV")
	listSchedulerCmd.MarkFlagsMutuallyExclusive("json", "csv")

	createSchedulerCmd.Flags().StringP("name", "n", "", "Name of the schedule (required)")
	createSchedulerCmd.Flags().StringP("cron", "c", "", "Cron expression (required)")
	createSchedulerCmd.Flags().StringP("workflow", "w", "", "Workflow to start (required)")
	createSchedulerCmd.Flags().StringP("input", "i", "", "Workflow input as JSON string")
	createSchedulerCmd.Flags().BoolP("paused", "p", false, "Create schedule in paused state")
	createSchedulerCmd.Flags().Int32("version", 0, "Workflow version (0 for latest)")

	updateSchedulerCmd.Flags().StringP("name", "n", "", "Name of the schedule (required)")
	updateSchedulerCmd.Flags().StringP("cron", "c", "", "Cron expression (required)")
	updateSchedulerCmd.Flags().StringP("workflow", "w", "", "Workflow to start (required)")
	updateSchedulerCmd.Flags().StringP("input", "i", "", "Workflow input as JSON string")
	updateSchedulerCmd.Flags().BoolP("paused", "p", false, "Pause schedule")
	updateSchedulerCmd.Flags().Int32("version", 0, "Workflow version (0 for latest)")

	searchSchedulerCmd.Flags().Int32P("count", "c", 10, "No of workflows to return (max 1000)")
	searchSchedulerCmd.Flags().StringP("workflow", "w", "", "Filter by workflow name")
	searchSchedulerCmd.Flags().StringP("status", "s", "", "Filter by status one of (COMPLETED, FAILED, PAUSED, RUNNING, TERMINATED, TIMED_OUT)")

	schedulerCmd.AddCommand(
		listSchedulerCmd,
		getSchedulerCmd,
		createSchedulerCmd,
		updateSchedulerCmd,
		deleteSchedulerCmd,
		pauseSchedulerCmd,
		resumeSchedulerCmd,
		searchSchedulerCmd,
	)
}

// parseSchedulerAPIError wraps parseAPIError and adds a hint when the server
// returns 404 for a scheduler endpoint — that typically means the scheduler
// module is not enabled on the target server (some custom OSS builds omit it).
func parseSchedulerAPIError(err error, defaultMsg string) error {
	var swaggerErr client.GenericSwaggerError
	if errors.As(err, &swaggerErr) && swaggerErr.StatusCode() == 404 {
		return fmt.Errorf("%s: scheduler API returned 404.\n"+
			"Hint: schedules require the scheduler module on the Conductor server. "+
			"The default OSS jar (conductor-oss/conductor) and Orkes Conductor both ship it; "+
			"custom OSS builds may not. Verify with: curl %s/scheduler/schedules", defaultMsg, configuredServerURL)
	}
	return parseAPIError(err, defaultMsg)
}
