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
	"net/http"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/conductor-oss/conductor-cli/internal"
	"github.com/conductor-sdk/conductor-go/sdk/model"
	"github.com/spf13/cobra"
)

var secretCmd = &cobra.Command{
	Use:     "secret",
	Short:   "Secret management",
	GroupID: "conductor",
}

var (
	listSecretsCmd = &cobra.Command{
		Use:          "list",
		Short:        "List all secrets",
		RunE:         listSecrets,
		SilenceUsage: true,
		Example:      "conductor secret list --with-tags",
	}

	getSecretCmd = &cobra.Command{
		Use:          "get <key>",
		Short:        "Get secret value",
		RunE:         getSecret,
		SilenceUsage: true,
		Example:      "conductor secret get db_password --show-value",
	}

	putSecretCmd = &cobra.Command{
		Use:          "put <key> [value]",
		Short:        "Create or update a secret",
		Long:         "Create or update a secret. Value can be provided as argument, via --value flag, or from stdin",
		RunE:         putSecret,
		SilenceUsage: true,
		Example: `  conductor secret put db_password mySecretValue

  conductor secret put db_password --value mySecretValue

  echo "mySecretValue" | conductor secret put db_password

  cat secret.txt | conductor secret put db_password`,
	}

	deleteSecretCmd = &cobra.Command{
		Use:          "delete <key>",
		Short:        "Delete a secret",
		RunE:         deleteSecret,
		SilenceUsage: true,
		Example:      "conductor secret delete db_password",
	}

	existsSecretCmd = &cobra.Command{
		Use:          "exists <key>",
		Short:        "Check if a secret exists",
		RunE:         existsSecret,
		SilenceUsage: true,
		Example:      "conductor secret exists db_password",
	}

	tagListCmd = &cobra.Command{
		Use:          "tag-list <key>",
		Short:        "List tags for a secret",
		RunE:         tagList,
		SilenceUsage: true,
		Example:      "conductor secret tag-list db_password",
	}

	tagAddCmd = &cobra.Command{
		Use:          "tag-add <key>",
		Short:        "Add tags to a secret",
		RunE:         tagAdd,
		SilenceUsage: true,
		Example: `  # Add single tag
  conductor secret tag-add db_password --tag env:prod

  # Add multiple tags
  conductor secret tag-add db_password --tag env:prod --tag team:backend`,
	}

	tagDeleteCmd = &cobra.Command{
		Use:          "tag-delete <key>",
		Short:        "Delete tags from a secret",
		RunE:         tagDelete,
		SilenceUsage: true,
		Example: `  # Delete single tag
  conductor secret tag-delete db_password --tag env:prod

  # Delete multiple tags
  conductor secret tag-delete db_password --tag env:prod --tag team:backend`,
	}

	cacheClearCmd = &cobra.Command{
		Use:          "cache-clear",
		Short:        "Clear secrets cache",
		Long:         "Clear secrets cache. Use --local or --redis flags to specify which cache to clear. If neither flag is provided, both caches will be cleared.",
		RunE:         cacheClear,
		SilenceUsage: true,
		Example: `  # Clear local cache
  conductor secret cache-clear --local

  # Clear Redis cache
  conductor secret cache-clear --redis

  # Clear both caches
  conductor secret cache-clear`,
	}
)

func listSecrets(cmd *cobra.Command, args []string) error {
	if !isEnterpriseServer() {
		return errors.New("command requires a different server connection type; use --server-type Enterprise or set CONDUCTOR_SERVER_TYPE=Enterprise")
	}

	secretClient := internal.GetSecretsClient()
	withTags, _ := cmd.Flags().GetBool("with-tags")

	outputFormat, err := GetOutputFormat(cmd)
	if err != nil {
		return err
	}

	ctx := context.Background()

	if withTags {
		// List secrets with tags
		//nolint:bodyclose // The Conductor SDK consumes and closes the response body.
		secrets, _, err := secretClient.ListSecretsWithTagsThatUserCanGrantAccessTo(ctx)
		if err != nil {
			return parseAPIError(err, "Failed to list secrets")
		}

		return printSecretsWithTags(secrets, outputFormat)
	} else {
		// List secret names only
		//nolint:bodyclose // The Conductor SDK consumes and closes the response body.
		secretNames, _, err := secretClient.ListAllSecretNames(ctx)
		if err != nil {
			return parseAPIError(err, "Failed to list secrets")
		}

		switch outputFormat {
		case OutputFormatJSON:
			data, err := json.MarshalIndent(secretNames, "", "  ")
			if err != nil {
				return fmt.Errorf("error marshaling secrets: %w", err)
			}
			fmt.Println(string(data))
		case OutputFormatCSV:
			csvWriter := NewCSVWriter()
			csvWriter.WriteHeader("KEY")
			for _, name := range secretNames {
				csvWriter.WriteRow(name)
			}
			return csvWriter.Flush()
		default:
			// Print as simple list
			w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
			_, _ = fmt.Fprintln(w, "KEY")
			for _, name := range secretNames {
				_, _ = fmt.Fprintln(w, name)
			}
			return w.Flush()
		}
	}

	return nil
}

func getSecret(cmd *cobra.Command, args []string) error {
	if !isEnterpriseServer() {
		return errors.New("command requires a different server connection type; use --server-type Enterprise or set CONDUCTOR_SERVER_TYPE=Enterprise")
	}

	if len(args) == 0 {
		return cmd.Usage()
	}

	key := args[0]
	showValue, _ := cmd.Flags().GetBool("show-value")
	secretClient := internal.GetSecretsClient()

	ctx := context.Background()
	//nolint:bodyclose // The Conductor SDK consumes and closes the response body.
	value, _, err := secretClient.GetSecret(ctx, key)
	if err != nil {
		return parseAPIError(err, fmt.Sprintf("Failed to get secret '%s'", key))
	}

	if showValue {
		fmt.Println(value)
	} else {
		fmt.Println("Secret exists. Use --show-value to display the actual value.")
	}

	return nil
}

func putSecret(cmd *cobra.Command, args []string) error {
	if !isEnterpriseServer() {
		return errors.New("command requires a different server connection type; use --server-type Enterprise or set CONDUCTOR_SERVER_TYPE=Enterprise")
	}

	if len(args) == 0 {
		return cmd.Usage()
	}

	key := args[0]
	var value string

	// Get value from flag first
	flagValue, _ := cmd.Flags().GetString("value")
	switch {
	case flagValue != "":
		value = flagValue
	case len(args) > 1:
		// Get value from second argument
		value = args[1]
	default:
		// Check if reading from stdin (pipe)
		stat, _ := os.Stdin.Stat()
		if (stat.Mode() & os.ModeCharDevice) == 0 {
			// Reading from pipe
			data, err := os.ReadFile("/dev/stdin")
			if err != nil {
				return fmt.Errorf("error reading from stdin: %w", err)
			}
			value = strings.TrimSpace(string(data))
		} else {
			return errors.New("secret value required: provide as argument, --value flag, or via stdin")
		}
	}

	if value == "" {
		return errors.New("secret value cannot be empty")
	}

	secretClient := internal.GetSecretsClient()
	ctx := context.Background()
	//nolint:bodyclose // The Conductor SDK consumes and closes the response body.
	_, _, err := secretClient.PutSecret(ctx, value, key)
	if err != nil {
		return parseAPIError(err, fmt.Sprintf("Failed to put secret '%s'", key))
	}

	fmt.Printf("Secret '%s' saved successfully\n", key)
	return nil
}

func deleteSecret(cmd *cobra.Command, args []string) error {
	if !isEnterpriseServer() {
		return errors.New("command requires a different server connection type; use --server-type Enterprise or set CONDUCTOR_SERVER_TYPE=Enterprise")
	}

	if len(args) == 0 {
		return cmd.Usage()
	}

	key := args[0]

	// Confirm deletion
	if !confirmDeletion("secret", key) {
		fmt.Println("Deletion cancelled")
		return nil
	}

	secretClient := internal.GetSecretsClient()
	ctx := context.Background()
	//nolint:bodyclose // The Conductor SDK consumes and closes the response body.
	_, _, err := secretClient.DeleteSecret(ctx, key)
	if err != nil {
		return parseAPIError(err, fmt.Sprintf("Failed to delete secret '%s'", key))
	}

	fmt.Printf("Secret '%s' deleted successfully\n", key)
	return nil
}

func existsSecret(cmd *cobra.Command, args []string) error {
	if !isEnterpriseServer() {
		return errors.New("command requires a different server connection type; use --server-type Enterprise or set CONDUCTOR_SERVER_TYPE=Enterprise")
	}

	if len(args) == 0 {
		return cmd.Usage()
	}

	key := args[0]
	secretClient := internal.GetSecretsClient()

	ctx := context.Background()
	//nolint:bodyclose // The Conductor SDK consumes and closes the response body.
	_, resp, err := secretClient.SecretExists(ctx, key)
	if err != nil {
		return parseAPIError(err, fmt.Sprintf("Failed to check if secret '%s' exists", key))
	}

	if resp.StatusCode == http.StatusOK {
		fmt.Printf("Secret '%s' exists\n", key)
	} else {
		fmt.Printf("Secret '%s' does not exist\n", key)
	}

	return nil
}

func tagList(cmd *cobra.Command, args []string) error {
	if !isEnterpriseServer() {
		return errors.New("command requires a different server connection type; use --server-type Enterprise or set CONDUCTOR_SERVER_TYPE=Enterprise")
	}

	if len(args) == 0 {
		return cmd.Usage()
	}

	key := args[0]
	secretClient := internal.GetSecretsClient()

	ctx := context.Background()
	//nolint:bodyclose // The Conductor SDK consumes and closes the response body.
	tags, _, err := secretClient.GetTags(ctx, key)
	if err != nil {
		return parseAPIError(err, fmt.Sprintf("Failed to get tags for secret '%s'", key))
	}

	outputFormat, err := GetOutputFormat(cmd)
	if err != nil {
		return err
	}

	switch outputFormat {
	case OutputFormatJSON:
		data, err := json.MarshalIndent(tags, "", "  ")
		if err != nil {
			return fmt.Errorf("error marshaling tags: %w", err)
		}
		fmt.Println(string(data))
	case OutputFormatCSV:
		csvWriter := NewCSVWriter()
		csvWriter.WriteHeader("KEY", "VALUE", "TYPE")
		for _, tag := range tags {
			csvWriter.WriteRow(tag.Key, tag.Value, tag.Type_)
		}
		return csvWriter.Flush()
	default:
		if len(tags) == 0 {
			fmt.Println("No tags found")
			return nil
		}

		// Print as table
		w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
		_, _ = fmt.Fprintln(w, "KEY\tVALUE\tTYPE")
		for _, tag := range tags {
			tagType := tag.Type_
			if tagType == "" {
				tagType = "-"
			}
			_, _ = fmt.Fprintf(w, "%s\t%s\t%s\n", tag.Key, tag.Value, tagType)
		}
		return w.Flush()
	}

	return nil
}

func tagAdd(cmd *cobra.Command, args []string) error {
	if !isEnterpriseServer() {
		return errors.New("command requires a different server connection type; use --server-type Enterprise or set CONDUCTOR_SERVER_TYPE=Enterprise")
	}

	if len(args) == 0 {
		return cmd.Usage()
	}

	key := args[0]
	tagStrings, _ := cmd.Flags().GetStringArray("tag")

	if len(tagStrings) == 0 {
		return errors.New("at least one --tag flag is required")
	}

	// Parse tags
	tags := make([]model.Tag, 0, len(tagStrings))
	for _, tagStr := range tagStrings {
		parts := strings.SplitN(tagStr, ":", 2)
		if len(parts) != 2 {
			return fmt.Errorf("invalid tag format '%s': expected key:value", tagStr)
		}
		tags = append(tags, model.Tag{
			Key:   strings.TrimSpace(parts[0]),
			Value: strings.TrimSpace(parts[1]),
			Type_: "metadata",
		})
	}

	secretClient := internal.GetSecretsClient()
	ctx := context.Background()
	//nolint:bodyclose // The Conductor SDK consumes and closes the response body.
	_, err := secretClient.PutTagForSecret(ctx, tags, key)
	if err != nil {
		return parseAPIError(err, fmt.Sprintf("Failed to add tags to secret '%s'", key))
	}

	fmt.Printf("Tags added to secret '%s' successfully\n", key)
	return nil
}

func tagDelete(cmd *cobra.Command, args []string) error {
	if !isEnterpriseServer() {
		return errors.New("command requires a different server connection type; use --server-type Enterprise or set CONDUCTOR_SERVER_TYPE=Enterprise")
	}

	if len(args) == 0 {
		return cmd.Usage()
	}

	key := args[0]
	tagStrings, _ := cmd.Flags().GetStringArray("tag")

	if len(tagStrings) == 0 {
		return errors.New("at least one --tag flag is required")
	}

	// Parse tags
	tags := make([]model.Tag, 0, len(tagStrings))
	for _, tagStr := range tagStrings {
		parts := strings.SplitN(tagStr, ":", 2)
		if len(parts) != 2 {
			return fmt.Errorf("invalid tag format '%s': expected key:value", tagStr)
		}
		tags = append(tags, model.Tag{
			Key:   strings.TrimSpace(parts[0]),
			Value: strings.TrimSpace(parts[1]),
			Type_: "metadata",
		})
	}

	secretClient := internal.GetSecretsClient()
	ctx := context.Background()
	//nolint:bodyclose // The Conductor SDK consumes and closes the response body.
	_, err := secretClient.DeleteTagForSecret(ctx, tags, key)
	if err != nil {
		return parseAPIError(err, fmt.Sprintf("Failed to delete tags from secret '%s'", key))
	}

	fmt.Printf("Tags deleted from secret '%s' successfully\n", key)
	return nil
}

func cacheClear(cmd *cobra.Command, args []string) error {
	if !isEnterpriseServer() {
		return errors.New("command requires a different server connection type; use --server-type Enterprise or set CONDUCTOR_SERVER_TYPE=Enterprise")
	}

	local, _ := cmd.Flags().GetBool("local")
	redis, _ := cmd.Flags().GetBool("redis")

	// If neither flag is set, clear both
	if !local && !redis {
		local = true
		redis = true
	}

	secretClient := internal.GetSecretsClient()
	ctx := context.Background()

	if local {
		//nolint:bodyclose // The Conductor SDK consumes and closes the response body.
		result, _, err := secretClient.ClearLocalCache(ctx)
		if err != nil {
			return parseAPIError(err, "Failed to clear local cache")
		}

		fmt.Println("Local cache cleared successfully")
		if len(result) > 0 {
			data, _ := json.MarshalIndent(result, "", "  ")
			fmt.Println(string(data))
		}
	}

	if redis {
		//nolint:bodyclose // The Conductor SDK consumes and closes the response body.
		result, _, err := secretClient.ClearRedisCache(ctx)
		if err != nil {
			return parseAPIError(err, "Failed to clear Redis cache")
		}

		fmt.Println("Redis cache cleared successfully")
		if len(result) > 0 {
			data, _ := json.MarshalIndent(result, "", "  ")
			fmt.Println(string(data))
		}
	}

	return nil
}

func init() {
	rootCmd.AddCommand(secretCmd)

	// List command flags
	listSecretsCmd.Flags().Bool("with-tags", false, "Include tags in the output")
	listSecretsCmd.Flags().Bool("json", false, "Output as JSON")
	listSecretsCmd.Flags().Bool("csv", false, "Output as CSV")
	listSecretsCmd.MarkFlagsMutuallyExclusive("json", "csv")

	// Get command flags
	getSecretCmd.Flags().Bool("show-value", false, "Display the actual secret value")

	// Put command flags
	putSecretCmd.Flags().String("value", "", "Secret value")

	// Tag list command flags
	tagListCmd.Flags().Bool("json", false, "Output as JSON")
	tagListCmd.Flags().Bool("csv", false, "Output as CSV")
	tagListCmd.MarkFlagsMutuallyExclusive("json", "csv")

	// Tag add command flags
	tagAddCmd.Flags().StringArray("tag", []string{}, "Tag in key:value format (repeatable)")
	_ = tagAddCmd.MarkFlagRequired("tag")

	// Tag delete command flags
	tagDeleteCmd.Flags().StringArray("tag", []string{}, "Tag in key:value format (repeatable)")
	_ = tagDeleteCmd.MarkFlagRequired("tag")

	// Cache clear command flags
	cacheClearCmd.Flags().Bool("local", false, "Clear local cache only")
	cacheClearCmd.Flags().Bool("redis", false, "Clear Redis cache only")

	secretCmd.AddCommand(
		listSecretsCmd,
		getSecretCmd,
		putSecretCmd,
		deleteSecretCmd,
		existsSecretCmd,
		tagListCmd,
		tagAddCmd,
		tagDeleteCmd,
		cacheClearCmd,
	)
}

func secretTagPairs(tags []model.Tag) []string {
	pairs := make([]string, 0, len(tags))
	for _, tag := range tags {
		pairs = append(pairs, tag.Key+":"+tag.Value)
	}
	return pairs
}

func secretTagSummary(tags []model.Tag) string {
	tagStr := "-"
	if len(tags) > 0 {
		tagPairs := secretTagPairs(tags)
		tagStr = strings.Join(tagPairs, ", ")
		if len(tagStr) > 50 {
			tagStr = tagStr[:47] + "..."
		}
	}
	return tagStr
}

func printSecretsWithTags(secrets []model.Secret, outputFormat OutputFormat) error {
	switch outputFormat {
	case OutputFormatJSON:
		data, err := json.MarshalIndent(secrets, "", "  ")
		if err != nil {
			return fmt.Errorf("error marshaling secrets: %w", err)
		}
		fmt.Println(string(data))
	case OutputFormatCSV:
		csvWriter := NewCSVWriter()
		csvWriter.WriteHeader("KEY", "TAGS")
		for _, secret := range secrets {
			tagPairs := secretTagPairs(secret.Tags)
			csvWriter.WriteRow(secret.Name, strings.Join(tagPairs, "; "))
		}
		return csvWriter.Flush()
	default:
		// Print as table
		w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
		_, _ = fmt.Fprintln(w, "KEY\tTAGS")
		for _, secret := range secrets {
			tagStr := secretTagSummary(secret.Tags)
			_, _ = fmt.Fprintf(w, "%s\t%s\n", secret.Name, tagStr)
		}
		return w.Flush()
	}
	return nil
}
