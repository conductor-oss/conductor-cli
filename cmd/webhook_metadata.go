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
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/conductor-oss/conductor-cli/internal"
	"github.com/conductor-sdk/conductor-go/sdk/model"
	"github.com/spf13/cobra"
)

var webhookCmd = &cobra.Command{
	Use:     "webhook",
	Short:   "Webhook management",
	GroupID: "conductor",
}

var (
	listWebHookMetadataCmd = &cobra.Command{
		Use:          "list",
		Short:        "List Webhooks",
		RunE:         list,
		SilenceUsage: true,
	}

	deleteWebHookMetadataCmd = &cobra.Command{
		Use:          "delete <webhook_id>",
		Short:        "Delete Webhook",
		RunE:         deleteWebhook,
		SilenceUsage: true,
		Example:      "conductor webhook delete <webhook_id>",
	}

	getWebHookMetadataCmd = &cobra.Command{
		Use:          "get <webhook_id>",
		Short:        "Get Webhook",
		RunE:         get,
		SilenceUsage: true,
		Example:      "conductor webhook get <webhook_id>",
	}

	createWebHookMetadataCmd = &cobra.Command{
		Use:          "create",
		Short:        "Create Webhook",
		RunE:         create,
		SilenceUsage: true,
		Example:      "conductor webhook create --name my-webhook --file webhook.json",
	}

	updateWebHookMetadataCmd = &cobra.Command{
		Use:          "update <webhook_id>",
		Short:        "Update Webhook",
		RunE:         updateWebhook,
		SilenceUsage: true,
		Example:      "conductor webhook update <webhook_id> --file webhook.json",
	}
)

func list(cmd *cobra.Command, args []string) error {
	if !isEnterpriseServer() {
		return errors.New("command requires a different server connection type; use --server-type Enterprise or set CONDUCTOR_SERVER_TYPE=Enterprise")
	}

	webhookClient := internal.GetWebhooksConfigClient()
	//nolint:bodyclose // The Conductor SDK consumes and closes the response body.
	webhooks, _, err := webhookClient.GetAllWebhook(context.Background())
	if err != nil {
		return parseAPIError(err, "Failed to list webhooks")
	}

	outputFormat, err := GetOutputFormat(cmd)
	if err != nil {
		return err
	}

	switch outputFormat {
	case OutputFormatJSON:
		data, err := json.MarshalIndent(webhooks, "", "  ")
		if err != nil {
			return fmt.Errorf("error marshaling webhooks: %w", err)
		}
		fmt.Println(string(data))
	case OutputFormatCSV:
		csvWriter := NewCSVWriter()
		csvWriter.WriteHeader("NAME", "WEBHOOK ID", "WORKFLOWS", "URL")
		for _, webhook := range webhooks {
			workflows := webhookWorkflowNames(webhook)
			workflowStr := strings.Join(workflows, "; ")
			webhookURL := "/api/webhook/" + webhook.Id
			csvWriter.WriteRow(webhook.Name, webhook.Id, workflowStr, webhookURL)
		}
		return csvWriter.Flush()
	default:
		// Print as table
		w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
		_, _ = fmt.Fprintln(w, "NAME\tWEBHOOK ID\tWORKFLOWS\tURL")
		for _, webhook := range webhooks {
			// Get workflow names from both fields
			workflows := webhookWorkflowNames(webhook)

			workflowStr := "-"
			if len(workflows) > 0 {
				workflowStr = strings.Join(workflows, ", ")
				if len(workflowStr) > 30 {
					workflowStr = workflowStr[:27] + "..."
				}
			}

			// Construct webhook URL (standard Conductor webhook URL format)
			webhookURL := "/api/webhook/" + webhook.Id

			_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\n",
				webhook.Name,
				webhook.Id,
				workflowStr,
				webhookURL,
			)
		}
		return w.Flush()
	}

	return nil
}

func deleteWebhook(cmd *cobra.Command, args []string) error {
	if !isEnterpriseServer() {
		return errors.New("command requires a different server connection type; use --server-type Enterprise or set CONDUCTOR_SERVER_TYPE=Enterprise")
	}

	var id string

	// Check args first
	if len(args) > 0 {
		id = args[0]
	} else {
		// Check if reading from stdin (pipe)
		stat, _ := os.Stdin.Stat()
		if (stat.Mode() & os.ModeCharDevice) == 0 {
			// Reading from pipe
			data, err := os.ReadFile("/dev/stdin")
			if err != nil {
				return fmt.Errorf("error reading from stdin: %w", err)
			}
			id = strings.TrimSpace(string(data))
		} else {
			return cmd.Usage()
		}
	}

	// Confirm deletion
	if !confirmDeletion("webhook", id) {
		fmt.Println("Deletion cancelled")
		return nil
	}

	webhookClient := internal.GetWebhooksConfigClient()
	//nolint:bodyclose // The Conductor SDK consumes and closes the response body.
	_, err := webhookClient.DeleteWebhook(context.Background(), id)
	if err != nil {
		return err
	}

	fmt.Printf("Webhook %s deleted successfully\n", id)
	return nil
}

func get(cmd *cobra.Command, args []string) error {
	if !isEnterpriseServer() {
		return errors.New("command requires a different server connection type; use --server-type Enterprise or set CONDUCTOR_SERVER_TYPE=Enterprise")
	}

	if len(args) == 0 {
		return cmd.Usage()
	}

	webhookClient := internal.GetWebhooksConfigClient()
	//nolint:bodyclose // The Conductor SDK consumes and closes the response body.
	webhook, _, err := webhookClient.GetWebhook(context.Background(), args[0])
	if err != nil {
		return parseAPIError(err, fmt.Sprintf("Failed to get webhook '%s'", args[0]))
	}

	data, _ := json.MarshalIndent(webhook, "", "   ")
	fmt.Println(string(data))
	return nil
}

func create(cmd *cobra.Command, args []string) error {
	if !isEnterpriseServer() {
		return errors.New("command requires a different server connection type; use --server-type Enterprise or set CONDUCTOR_SERVER_TYPE=Enterprise")
	}

	name, _ := cmd.Flags().GetString("name")
	file, _ := cmd.Flags().GetString("file")
	workflowsToStart, _ := cmd.Flags().GetString("workflows-to-start")
	receiverWorkflows, _ := cmd.Flags().GetString("receiver-workflows")
	sourcePlatform, _ := cmd.Flags().GetString("source-platform")
	verifier, _ := cmd.Flags().GetString("verifier")
	headers, _ := cmd.Flags().GetString("headers")

	var webhookConfig model.WebhookConfig
	var data []byte
	var err error

	// Check if using file or flags first
	switch {
	case file != "":
		// Read from file
		// #nosec G304 -- The CLI reads a file selected by the local user.
		data, err = os.ReadFile(file)
		if err != nil {
			return fmt.Errorf("error reading file: %w", err)
		}
		err = json.Unmarshal(data, &webhookConfig)
		if err != nil {
			return fmt.Errorf("error parsing JSON: %w", err)
		}
	case name != "" || sourcePlatform != "" || verifier != "":
		// Build from flags
		webhookConfig = model.WebhookConfig{
			Name: name,
		}

		webhookConfig.SourcePlatform = sourcePlatform

		webhookConfig.Verifier = verifier

		webhookConfig.Headers = parseHeaderMap(headers)

		webhookConfig.WorkflowsToStart = parseWorkflowMap(workflowsToStart)

		if receiverWorkflows != "" {
			webhookConfig.ReceiverWorkflowNamesToVersions = parseWorkflowMap(receiverWorkflows)
		}
	default:
		// Reading from stdin (pipe)
		stat, _ := os.Stdin.Stat()
		if (stat.Mode() & os.ModeCharDevice) == 0 {
			data, err = os.ReadFile("/dev/stdin")
			if err != nil {
				return fmt.Errorf("error reading from stdin: %w", err)
			}
			err = json.Unmarshal(data, &webhookConfig)
			if err != nil {
				return fmt.Errorf("error parsing JSON from stdin: %w", err)
			}
		} else {
			return cmd.Usage()
		}
	}

	webhookClient := internal.GetWebhooksConfigClient()
	//nolint:bodyclose // The Conductor SDK consumes and closes the response body.
	result, _, err := webhookClient.CreateWebhook(context.Background(), webhookConfig)
	if err != nil {
		return fmt.Errorf("error creating webhook: %w", err)
	}

	data, _ = json.MarshalIndent(result, "", "   ")
	fmt.Println(string(data))
	return nil
}

func updateWebhook(cmd *cobra.Command, args []string) error {
	if !isEnterpriseServer() {
		return errors.New("command requires a different server connection type; use --server-type Enterprise or set CONDUCTOR_SERVER_TYPE=Enterprise")
	}

	if len(args) == 0 {
		return cmd.Usage()
	}

	id := args[0]
	file, _ := cmd.Flags().GetString("file")

	var data []byte
	var err error

	// Check file flag first
	if file != "" {
		// Read from file
		// #nosec G304 -- The CLI reads a file selected by the local user.
		data, err = os.ReadFile(file)
		if err != nil {
			return fmt.Errorf("error reading file: %w", err)
		}
	} else {
		// Check if reading from stdin (pipe)
		stat, _ := os.Stdin.Stat()
		if (stat.Mode() & os.ModeCharDevice) == 0 {
			// Reading from pipe
			data, err = os.ReadFile("/dev/stdin")
			if err != nil {
				return fmt.Errorf("error reading from stdin: %w", err)
			}
		} else {
			return errors.New("--file is required or pipe JSON to stdin")
		}
	}

	var webhookConfig model.WebhookConfig
	err = json.Unmarshal(data, &webhookConfig)
	if err != nil {
		return fmt.Errorf("error parsing JSON: %w", err)
	}

	webhookClient := internal.GetWebhooksConfigClient()
	//nolint:bodyclose // The Conductor SDK consumes and closes the response body.
	result, _, err := webhookClient.UpdateWebhook(context.Background(), webhookConfig, id)
	if err != nil {
		return fmt.Errorf("error updating webhook: %w", err)
	}

	data, _ = json.MarshalIndent(result, "", "   ")
	fmt.Println(string(data))
	return nil
}

// parseWorkflowMap parses a string like "workflow1:1,workflow2:2" into a map
func parseWorkflowMap(input string) map[string]int32 {
	result := make(map[string]int32)
	if input == "" {
		return result
	}

	pairs := strings.SplitSeq(input, ",")
	for pair := range pairs {
		parts := strings.Split(strings.TrimSpace(pair), ":")
		if len(parts) == 2 {
			version, err := strconv.ParseInt(parts[1], 10, 32)
			if err == nil {
				result[parts[0]] = int32(version)
			}
		}
	}
	return result
}

// parseHeaderMap parses a string like "key1:value1,key2:value2" into a map
func parseHeaderMap(input string) map[string]string {
	result := make(map[string]string)
	if input == "" {
		return result
	}

	pairs := strings.SplitSeq(input, ",")
	for pair := range pairs {
		parts := strings.SplitN(strings.TrimSpace(pair), ":", 2)
		if len(parts) == 2 {
			result[parts[0]] = parts[1]
		}
	}
	return result
}

func init() {
	rootCmd.AddCommand(webhookCmd)

	listWebHookMetadataCmd.Flags().Bool("json", false, "Output as JSON")
	listWebHookMetadataCmd.Flags().Bool("csv", false, "Output as CSV")
	listWebHookMetadataCmd.MarkFlagsMutuallyExclusive("json", "csv")

	createWebHookMetadataCmd.Flags().String("name", "", "Webhook name")
	createWebHookMetadataCmd.Flags().String("file", "", "JSON file containing webhook configuration")
	createWebHookMetadataCmd.Flags().String("workflows-to-start", "", "Workflows to start (format: workflow1:version1,workflow2:version2)")
	createWebHookMetadataCmd.Flags().String("receiver-workflows", "", "Receiver workflows (format: workflow1:version1,workflow2:version2)")
	createWebHookMetadataCmd.Flags().String("source-platform", "", "Source platform (e.g., Custom, GitHub, Slack)")
	createWebHookMetadataCmd.Flags().String("verifier", "", "Verifier type (e.g., HEADER_BASED)")
	createWebHookMetadataCmd.Flags().String("headers", "", "Headers as key:value pairs (format: key1:value1,key2:value2)")

	updateWebHookMetadataCmd.Flags().String("file", "", "JSON file containing webhook configuration (required)")
	_ = updateWebHookMetadataCmd.MarkFlagRequired("file")

	webhookCmd.AddCommand(
		listWebHookMetadataCmd,
		getWebHookMetadataCmd,
		createWebHookMetadataCmd,
		updateWebHookMetadataCmd,
		deleteWebHookMetadataCmd,
	)
}

func webhookWorkflowNames(webhook model.WebhookConfig) []string {
	workflows := []string{}
	for name := range webhook.WorkflowsToStart {
		workflows = append(workflows, name)
	}
	for name := range webhook.ReceiverWorkflowNamesToVersions {
		workflows = append(workflows, name)
	}
	return workflows
}
