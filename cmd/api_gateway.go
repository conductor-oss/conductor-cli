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
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"text/tabwriter"

	"github.com/conductor-oss/conductor-cli/internal"
	"github.com/conductor-sdk/conductor-go/sdk/client"
	"github.com/conductor-sdk/conductor-go/sdk/model/gateway"
	"github.com/spf13/cobra"
)

const (
	errAPIGatewayEnterpriseOnly = "API Gateway management is only available in Enterprise. Not supported in OSS Conductor"
)

var (
	apiGatewayCmd = &cobra.Command{
		Use:     "api-gateway",
		Short:   "API Gateway management commands (Orkes Conductor only)",
		Long:    "Manage API Gateway services, routes, and authentication configurations.\n\n⚠️  Requires Orkes Conductor. These commands are not available in OSS Conductor.",
		GroupID: "conductor",
	}

	// Service commands
	serviceCmd = &cobra.Command{
		Use:   "service",
		Short: "Manage API Gateway services",
		Long:  "Create, read, update, and delete API Gateway services.",
	}

	serviceListCmd = &cobra.Command{
		Use:          "list",
		Short:        "List all API Gateway services",
		RunE:         listServices,
		SilenceUsage: true,
	}

	serviceGetCmd = &cobra.Command{
		Use:          "get <service_id>",
		Short:        "Get an API Gateway service by ID",
		RunE:         getService,
		SilenceUsage: true,
		Args:         cobra.ExactArgs(1),
	}

	serviceCreateCmd = &cobra.Command{
		Use:          "create [file]",
		Short:        "Create an API Gateway service from a JSON file or flags",
		Long:         "Create an API Gateway service. You can either provide a JSON file or use command-line flags.",
		RunE:         createService,
		SilenceUsage: true,
	}

	serviceUpdateCmd = &cobra.Command{
		Use:          "update <service_id> <file>",
		Short:        "Update an API Gateway service",
		RunE:         updateService,
		SilenceUsage: true,
		Args:         cobra.ExactArgs(2),
	}

	serviceDeleteCmd = &cobra.Command{
		Use:          "delete <service_id>",
		Short:        "Delete an API Gateway service",
		RunE:         deleteService,
		SilenceUsage: true,
		Args:         cobra.ExactArgs(1),
	}

	// Auth config commands
	authConfigCmd = &cobra.Command{
		Use:   "auth",
		Short: "Manage API Gateway authentication configurations",
		Long:  "Create, read, update, and delete API Gateway authentication configurations.",
	}

	authConfigListCmd = &cobra.Command{
		Use:          "list",
		Short:        "List all authentication configurations",
		RunE:         listAuthConfigs,
		SilenceUsage: true,
	}

	authConfigGetCmd = &cobra.Command{
		Use:          "get <auth_config_id>",
		Short:        "Get an authentication configuration by ID",
		RunE:         getAuthConfig,
		SilenceUsage: true,
		Args:         cobra.ExactArgs(1),
	}

	authConfigCreateCmd = &cobra.Command{
		Use:          "create [file]",
		Short:        "Create an authentication configuration from a JSON file or flags",
		Long:         "Create an authentication configuration. You can either provide a JSON file or use command-line flags.",
		RunE:         createAuthConfig,
		SilenceUsage: true,
	}

	authConfigUpdateCmd = &cobra.Command{
		Use:          "update <auth_config_id> <file>",
		Short:        "Update an authentication configuration",
		RunE:         updateAuthConfig,
		SilenceUsage: true,
		Args:         cobra.ExactArgs(2),
	}

	authConfigDeleteCmd = &cobra.Command{
		Use:          "delete <auth_config_id>",
		Short:        "Delete an authentication configuration",
		RunE:         deleteAuthConfig,
		SilenceUsage: true,
		Args:         cobra.ExactArgs(1),
	}

	// Route commands
	routeCmd = &cobra.Command{
		Use:   "route",
		Short: "Manage API Gateway routes",
		Long:  "Create, read, update, and delete API Gateway routes within services.",
	}

	routeListCmd = &cobra.Command{
		Use:          "list <service_id>",
		Short:        "List all routes for a service",
		RunE:         listRoutes,
		SilenceUsage: true,
		Args:         cobra.ExactArgs(1),
	}

	routeCreateCmd = &cobra.Command{
		Use:          "create <service_id> [file]",
		Short:        "Create a route for a service from a JSON file or flags",
		Long:         "Create a route for a service. You can either provide a JSON file or use command-line flags.",
		RunE:         createRoute,
		SilenceUsage: true,
	}

	routeUpdateCmd = &cobra.Command{
		Use:          "update <service_id> <route_path> <file>",
		Short:        "Update a route for a service",
		RunE:         updateRoute,
		SilenceUsage: true,
		Args:         cobra.ExactArgs(3),
	}

	routeDeleteCmd = &cobra.Command{
		Use:          "delete <service_id> <http_method> <route_path>",
		Short:        "Delete a route from a service",
		RunE:         deleteRoute,
		SilenceUsage: true,
		Args:         cobra.ExactArgs(3),
	}
)

// ==================== Service Functions ====================

func getGatewayClient() client.ApiGatewayClient {
	return internal.GetGatewayClient()
}

func listServices(cmd *cobra.Command, args []string) error {
	if !isEnterpriseServer() {
		return errors.New(errAPIGatewayEnterpriseOnly)
	}

	complete, _ := cmd.Flags().GetBool("complete")

	gatewayClient := getGatewayClient()
	//nolint:bodyclose // The Conductor SDK consumes and closes the response body.
	services, _, err := gatewayClient.GetAllServices(context.Background())
	if err != nil {
		return fmt.Errorf("error listing services: %w", err)
	}

	if complete {
		data, err := json.MarshalIndent(services, "", "  ")
		if err != nil {
			return fmt.Errorf("error marshaling services: %w", err)
		}
		fmt.Println(string(data))
		return nil
	}

	// Print as table
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
	_, _ = fmt.Fprintln(w, "ID\tNAME\tPATH\tENABLED\tAUTH CONFIG\tROUTES")
	for _, service := range services {
		enabled := "false"
		if service.Enabled {
			enabled = "true"
		}
		routeCount := len(service.Routes)
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%d\n",
			service.Id,
			service.Name,
			service.Path,
			enabled,
			service.AuthConfigId,
			routeCount,
		)
	}
	return w.Flush()

}

func getService(cmd *cobra.Command, args []string) error {
	if !isEnterpriseServer() {
		return errors.New(errAPIGatewayEnterpriseOnly)
	}

	serviceId := args[0]
	gatewayClient := getGatewayClient()
	//nolint:bodyclose // The Conductor SDK consumes and closes the response body.
	service, _, err := gatewayClient.GetService(context.Background(), serviceId)
	if err != nil {
		return fmt.Errorf("error getting service: %w", err)
	}

	data, err := json.MarshalIndent(service, "", "  ")
	if err != nil {
		return fmt.Errorf("error marshaling service: %w", err)
	}

	fmt.Println(string(data))
	return nil
}

func createService(cmd *cobra.Command, args []string) error {
	if !isEnterpriseServer() {
		return errors.New(errAPIGatewayEnterpriseOnly)
	}

	var service gateway.ApiGatewayService

	// Check if file was provided
	if len(args) > 0 {
		// Load from file
		filePath := args[0]
		// #nosec G304 -- The CLI reads a file selected by the local user.
		fileData, err := os.ReadFile(filePath)
		if err != nil {
			return fmt.Errorf("error reading file: %w", err)
		}

		if err := json.Unmarshal(fileData, &service); err != nil {
			return fmt.Errorf("error parsing JSON: %w", err)
		}
	} else {
		// Build from flags
		serviceId, _ := cmd.Flags().GetString("service-id")
		name, _ := cmd.Flags().GetString("name")
		path, _ := cmd.Flags().GetString("path")
		description, _ := cmd.Flags().GetString("description")
		enabled, _ := cmd.Flags().GetBool("enabled")
		mcpEnabled, _ := cmd.Flags().GetBool("mcp-enabled")
		authConfigId, _ := cmd.Flags().GetString("auth-config-id")

		// If no flags provided, show usage
		if serviceId == "" && name == "" && path == "" && description == "" && authConfigId == "" {
			return cmd.Usage()
		}

		// Validate required fields
		if serviceId == "" {
			return errors.New("--service-id is required when not using a file")
		}
		if path == "" {
			return errors.New("--path is required when not using a file")
		}

		service = gateway.ApiGatewayService{
			Id:           serviceId,
			Name:         name,
			Path:         path,
			Description:  description,
			Enabled:      enabled,
			McpEnabled:   mcpEnabled,
			AuthConfigId: authConfigId,
		}

		service.CorsConfig = serviceCORSConfig(cmd)
	}

	gatewayClient := getGatewayClient()
	//nolint:bodyclose // The Conductor SDK consumes and closes the response body.
	_, err := gatewayClient.CreateService(context.Background(), service)
	if err != nil {
		return fmt.Errorf("error creating service: %w", err)
	}

	displayName := cmp.Or(service.Name, service.Id)
	fmt.Printf("Service created successfully: %s\n", displayName)
	return nil
}

func updateService(cmd *cobra.Command, args []string) error {
	if !isEnterpriseServer() {
		return errors.New(errAPIGatewayEnterpriseOnly)
	}

	serviceId := args[0]
	filePath := args[1]

	// #nosec G304 -- The CLI reads a file selected by the local user.
	fileData, err := os.ReadFile(filePath)
	if err != nil {
		return fmt.Errorf("error reading file: %w", err)
	}

	var service gateway.ApiGatewayService
	if err = json.Unmarshal(fileData, &service); err != nil {
		return fmt.Errorf("error parsing JSON: %w", err)
	}

	gatewayClient := getGatewayClient()
	//nolint:bodyclose // The Conductor SDK consumes and closes the response body.
	_, err = gatewayClient.UpdateService(context.Background(), serviceId, service)
	if err != nil {
		return fmt.Errorf("error updating service: %w", err)
	}

	fmt.Printf("Service updated successfully: %s\n", serviceId)
	return nil
}

func deleteService(cmd *cobra.Command, args []string) error {
	if !isEnterpriseServer() {
		return errors.New(errAPIGatewayEnterpriseOnly)
	}

	serviceId := args[0]

	if !confirmDeletion("service", serviceId) {
		fmt.Println("Deletion cancelled")
		return nil
	}

	gatewayClient := getGatewayClient()
	//nolint:bodyclose // The Conductor SDK consumes and closes the response body.
	_, err := gatewayClient.DeleteService(context.Background(), serviceId)
	if err != nil {
		return fmt.Errorf("error deleting service: %w", err)
	}

	fmt.Printf("Service deleted successfully: %s\n", serviceId)
	return nil
}

// ==================== Auth Config Functions ====================

func listAuthConfigs(cmd *cobra.Command, args []string) error {
	if !isEnterpriseServer() {
		return errors.New(errAPIGatewayEnterpriseOnly)
	}

	complete, _ := cmd.Flags().GetBool("complete")

	gatewayClient := getGatewayClient()
	//nolint:bodyclose // The Conductor SDK consumes and closes the response body.
	authConfigs, _, err := gatewayClient.GetAllAuthConfigs(context.Background())
	if err != nil {
		return fmt.Errorf("error listing auth configs: %w", err)
	}

	if complete {
		// #nosec G117 -- API key commands intentionally serialize API keys for the authenticated user.
		data, err := json.MarshalIndent(authConfigs, "", "  ")
		if err != nil {
			return fmt.Errorf("error marshaling auth configs: %w", err)
		}
		fmt.Println(string(data))
		return nil
	}

	// Print as table
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
	_, _ = fmt.Fprintln(w, "ID\tAUTH TYPE\tAPPLICATION ID\tAPI KEYS")
	for _, config := range authConfigs {
		apiKeyCount := len(config.ApiKeys)
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%d\n",
			config.Id,
			config.AuthType,
			config.ApplicationId,
			apiKeyCount,
		)
	}
	return w.Flush()

}

func getAuthConfig(cmd *cobra.Command, args []string) error {
	if !isEnterpriseServer() {
		return errors.New(errAPIGatewayEnterpriseOnly)
	}

	authConfigId := args[0]
	gatewayClient := getGatewayClient()
	//nolint:bodyclose // The Conductor SDK consumes and closes the response body.
	authConfig, _, err := gatewayClient.GetAuthConfig(context.Background(), authConfigId)
	if err != nil {
		return fmt.Errorf("error getting auth config: %w", err)
	}

	// #nosec G117 -- API key commands intentionally serialize API keys for the authenticated user.
	data, err := json.MarshalIndent(authConfig, "", "  ")
	if err != nil {
		return fmt.Errorf("error marshaling auth config: %w", err)
	}

	fmt.Println(string(data))
	return nil
}

func createAuthConfig(cmd *cobra.Command, args []string) error {
	if !isEnterpriseServer() {
		return errors.New(errAPIGatewayEnterpriseOnly)
	}

	var authConfig gateway.ApiGatewayAuthConfig

	// Check if file was provided
	if len(args) > 0 {
		// Load from file
		filePath := args[0]
		// #nosec G304 -- The CLI reads a file selected by the local user.
		fileData, err := os.ReadFile(filePath)
		if err != nil {
			return fmt.Errorf("error reading file: %w", err)
		}

		if err := json.Unmarshal(fileData, &authConfig); err != nil {
			return fmt.Errorf("error parsing JSON: %w", err)
		}
	} else {
		// Build from flags
		authConfigId, _ := cmd.Flags().GetString("auth-config-id")
		authType, _ := cmd.Flags().GetString("auth-type")
		applicationId, _ := cmd.Flags().GetString("application-id")
		apiKeys, _ := cmd.Flags().GetStringSlice("api-keys")

		// If no flags provided, show usage
		if authConfigId == "" && authType == "" && applicationId == "" {
			return cmd.Usage()
		}

		// Validate required fields
		if authConfigId == "" {
			return errors.New("--auth-config-id is required when not using a file")
		}
		if authType == "" {
			return errors.New("--auth-type is required when not using a file (API_KEY or NONE)")
		}

		authConfig = gateway.ApiGatewayAuthConfig{
			Id:            authConfigId,
			AuthType:      gateway.AuthType(authType),
			ApplicationId: applicationId,
			ApiKeys:       apiKeys,
		}
	}

	gatewayClient := getGatewayClient()
	//nolint:bodyclose // The Conductor SDK consumes and closes the response body.
	_, err := gatewayClient.CreateAuthConfig(context.Background(), authConfig)
	if err != nil {
		return fmt.Errorf("error creating auth config: %w", err)
	}

	fmt.Printf("Auth config created successfully: %s\n", authConfig.Id)
	return nil
}

func updateAuthConfig(cmd *cobra.Command, args []string) error {
	if !isEnterpriseServer() {
		return errors.New(errAPIGatewayEnterpriseOnly)
	}

	authConfigId := args[0]
	filePath := args[1]

	// #nosec G304 -- The CLI reads a file selected by the local user.
	fileData, err := os.ReadFile(filePath)
	if err != nil {
		return fmt.Errorf("error reading file: %w", err)
	}

	var authConfig gateway.ApiGatewayAuthConfig
	if err = json.Unmarshal(fileData, &authConfig); err != nil {
		return fmt.Errorf("error parsing JSON: %w", err)
	}

	gatewayClient := getGatewayClient()
	//nolint:bodyclose // The Conductor SDK consumes and closes the response body.
	_, err = gatewayClient.UpdateAuthConfig(context.Background(), authConfigId, authConfig)
	if err != nil {
		return fmt.Errorf("error updating auth config: %w", err)
	}

	fmt.Printf("Auth config updated successfully: %s\n", authConfigId)
	return nil
}

func deleteAuthConfig(cmd *cobra.Command, args []string) error {
	if !isEnterpriseServer() {
		return errors.New(errAPIGatewayEnterpriseOnly)
	}

	authConfigId := args[0]

	if !confirmDeletion("auth config", authConfigId) {
		fmt.Println("Deletion cancelled")
		return nil
	}

	gatewayClient := getGatewayClient()
	//nolint:bodyclose // The Conductor SDK consumes and closes the response body.
	_, err := gatewayClient.DeleteAuthConfig(context.Background(), authConfigId)
	if err != nil {
		return fmt.Errorf("error deleting auth config: %w", err)
	}

	fmt.Printf("Auth config deleted successfully: %s\n", authConfigId)
	return nil
}

// ==================== Route Functions ====================

func listRoutes(cmd *cobra.Command, args []string) error {
	if !isEnterpriseServer() {
		return errors.New(errAPIGatewayEnterpriseOnly)
	}

	complete, _ := cmd.Flags().GetBool("complete")
	serviceId := args[0]

	gatewayClient := getGatewayClient()
	//nolint:bodyclose // The Conductor SDK consumes and closes the response body.
	routes, _, err := gatewayClient.GetRoutes(context.Background(), serviceId)
	if err != nil {
		return fmt.Errorf("error listing routes: %w", err)
	}

	if complete {
		data, err := json.MarshalIndent(routes, "", "  ")
		if err != nil {
			return fmt.Errorf("error marshaling routes: %w", err)
		}
		fmt.Println(string(data))
		return nil
	}

	// Print as table
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
	_, _ = fmt.Fprintln(w, "METHOD\tPATH\tWORKFLOW\tVERSION\tEXECUTION MODE\tDESCRIPTION")
	for _, route := range routes {
		workflowName := ""
		workflowVersion := ""
		if route.MappedWorkflow != nil {
			workflowName = route.MappedWorkflow.Name
			if route.MappedWorkflow.Version > 0 {
				workflowVersion = strconv.Itoa(int(route.MappedWorkflow.Version))
			}
		}
		executionMode := route.WorkflowExecutionMode
		if executionMode == "" {
			executionMode = "-"
		}
		description := route.Description
		if description == "" {
			description = "-"
		}
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n",
			route.HttpMethod,
			route.Path,
			workflowName,
			workflowVersion,
			executionMode,
			description,
		)
	}
	return w.Flush()

}

func createRoute(cmd *cobra.Command, args []string) error {
	if !isEnterpriseServer() {
		return errors.New(errAPIGatewayEnterpriseOnly)
	}

	if len(args) < 1 {
		return cmd.Usage()
	}

	serviceId := args[0]
	var route gateway.ApiGatewayRoute

	// Check if file was provided
	if len(args) > 1 {
		// Load from file
		filePath := args[1]
		// #nosec G304 -- The CLI reads a file selected by the local user.
		fileData, err := os.ReadFile(filePath)
		if err != nil {
			return fmt.Errorf("error reading file: %w", err)
		}

		if err := json.Unmarshal(fileData, &route); err != nil {
			return fmt.Errorf("error parsing JSON: %w", err)
		}
	} else {
		// Build from flags
		httpMethod, _ := cmd.Flags().GetString("http-method")
		path, _ := cmd.Flags().GetString("path")
		description, _ := cmd.Flags().GetString("description")
		execModeFlag, _ := cmd.Flags().GetString("execution-mode")
		waitUntilTasks, _ := cmd.Flags().GetString("wait-until-tasks")
		workflowMetadata, _ := cmd.Flags().GetBool("workflow-metadata-in-output")
		workflowName, _ := cmd.Flags().GetString("workflow-name")
		workflowVersion, _ := cmd.Flags().GetInt32("workflow-version")
		requestMetadata, _ := cmd.Flags().GetBool("request-metadata-as-input")

		// If no flags provided, show usage
		if httpMethod == "" && path == "" && workflowName == "" {
			return cmd.Usage()
		}

		// Validate required fields
		if httpMethod == "" {
			return errors.New("--http-method is required when not using a file")
		}
		if path == "" {
			return errors.New("--path is required when not using a file")
		}
		if workflowName == "" {
			return errors.New("--workflow-name is required when not using a file")
		}

		execMode := routeExecutionMode(execModeFlag)

		route = gateway.ApiGatewayRoute{
			HttpMethod:               httpMethod,
			Path:                     path,
			Description:              description,
			WorkflowExecutionMode:    execMode,
			WaitUntilTasks:           waitUntilTasks,
			WorkflowMetadataInOutput: workflowMetadata,
			MappedWorkflow: &gateway.MappedWorkflow{
				Name:                   workflowName,
				Version:                workflowVersion,
				RequestMetadataAsInput: requestMetadata,
			},
		}
	}

	gatewayClient := getGatewayClient()
	//nolint:bodyclose // The Conductor SDK consumes and closes the response body.
	_, err := gatewayClient.CreateRoute(context.Background(), serviceId, route)
	if err != nil {
		return fmt.Errorf("error creating route: %w", err)
	}

	fmt.Printf("Route created successfully: %s %s\n", route.HttpMethod, route.Path)
	return nil
}

func updateRoute(cmd *cobra.Command, args []string) error {
	if !isEnterpriseServer() {
		return errors.New(errAPIGatewayEnterpriseOnly)
	}

	serviceId := args[0]
	routePath := args[1]
	filePath := args[2]

	// #nosec G304 -- The CLI reads a file selected by the local user.
	fileData, err := os.ReadFile(filePath)
	if err != nil {
		return fmt.Errorf("error reading file: %w", err)
	}

	var route gateway.ApiGatewayRoute
	if err = json.Unmarshal(fileData, &route); err != nil {
		return fmt.Errorf("error parsing JSON: %w", err)
	}

	gatewayClient := getGatewayClient()
	//nolint:bodyclose // The Conductor SDK consumes and closes the response body.
	_, err = gatewayClient.UpdateRoute(context.Background(), serviceId, routePath, route)
	if err != nil {
		return fmt.Errorf("error updating route: %w", err)
	}

	fmt.Printf("Route updated successfully: %s\n", routePath)
	return nil
}

func deleteRoute(cmd *cobra.Command, args []string) error {
	if !isEnterpriseServer() {
		return errors.New(errAPIGatewayEnterpriseOnly)
	}

	serviceId := args[0]
	httpMethod := args[1]
	routePath := args[2]

	if !confirmDeletion("route", fmt.Sprintf("%s %s", httpMethod, routePath)) {
		fmt.Println("Deletion cancelled")
		return nil
	}

	gatewayClient := getGatewayClient()
	//nolint:bodyclose // The Conductor SDK consumes and closes the response body.
	_, err := gatewayClient.DeleteRoute(context.Background(), serviceId, httpMethod, routePath)
	if err != nil {
		return fmt.Errorf("error deleting route: %w", err)
	}

	fmt.Printf("Route deleted successfully: %s %s\n", httpMethod, routePath)
	return nil
}

func init() {
	// Service subcommands
	serviceCmd.AddCommand(
		serviceListCmd,
		serviceGetCmd,
		serviceCreateCmd,
		serviceUpdateCmd,
		serviceDeleteCmd,
	)

	// Auth config subcommands
	authConfigCmd.AddCommand(
		authConfigListCmd,
		authConfigGetCmd,
		authConfigCreateCmd,
		authConfigUpdateCmd,
		authConfigDeleteCmd,
	)

	// Route subcommands
	routeCmd.AddCommand(
		routeListCmd,
		routeCreateCmd,
		routeUpdateCmd,
		routeDeleteCmd,
	)

	// Add to api-gateway command
	apiGatewayCmd.AddCommand(
		serviceCmd,
		authConfigCmd,
		routeCmd,
	)

	// Add flags
	serviceListCmd.Flags().Bool("complete", false, "Print complete JSON output")
	authConfigListCmd.Flags().Bool("complete", false, "Print complete JSON output")
	routeListCmd.Flags().Bool("complete", false, "Print complete JSON output")

	// Service create flags
	serviceCreateCmd.Flags().String("service-id", "", "Service ID (required when not using file)")
	serviceCreateCmd.Flags().String("name", "", "Display name of the service")
	serviceCreateCmd.Flags().String("path", "", "Base path for the service (required when not using file)")
	serviceCreateCmd.Flags().String("description", "", "Description of the service")
	serviceCreateCmd.Flags().Bool("enabled", true, "Enable the service")
	serviceCreateCmd.Flags().Bool("mcp-enabled", false, "Enable MCP for the service")
	serviceCreateCmd.Flags().String("auth-config-id", "", "Authentication configuration ID")
	serviceCreateCmd.Flags().StringSlice("cors-allowed-origins", nil, "CORS allowed origins (can be specified multiple times)")
	serviceCreateCmd.Flags().StringSlice("cors-allowed-methods", nil, "CORS allowed methods (can be specified multiple times)")
	serviceCreateCmd.Flags().StringSlice("cors-allowed-headers", nil, "CORS allowed headers (can be specified multiple times)")

	// Auth config create flags
	authConfigCreateCmd.Flags().String("auth-config-id", "", "Authentication configuration ID (required when not using file)")
	authConfigCreateCmd.Flags().String("auth-type", "", "Authentication type: API_KEY or NONE (required when not using file)")
	authConfigCreateCmd.Flags().String("application-id", "", "Application ID")
	authConfigCreateCmd.Flags().StringSlice("api-keys", nil, "API keys (can be specified multiple times)")

	// Route create flags
	routeCreateCmd.Flags().String("http-method", "", "HTTP method (GET, POST, PUT, DELETE, etc.) (required when not using file)")
	routeCreateCmd.Flags().String("path", "", "Route path (required when not using file)")
	routeCreateCmd.Flags().String("description", "", "Route description")
	routeCreateCmd.Flags().String("execution-mode", "SYNC", "Workflow execution mode (SYNC or ASYNC)")
	routeCreateCmd.Flags().String("wait-until-tasks", "", "Comma-separated task reference names to wait for")
	routeCreateCmd.Flags().Bool("workflow-metadata-in-output", false, "Include workflow metadata in output")
	routeCreateCmd.Flags().String("workflow-name", "", "Workflow name to map to this route (required when not using file)")
	routeCreateCmd.Flags().Int32("workflow-version", 0, "Workflow version (optional, uses latest if not specified)")
	routeCreateCmd.Flags().Bool("request-metadata-as-input", false, "Pass request metadata as workflow input")

	// Add to root
	rootCmd.AddCommand(apiGatewayCmd)
}

func serviceCORSConfig(cmd *cobra.Command) *gateway.CorsConfig {
	// Build CORS config if any CORS flags are provided
	corsOrigins, _ := cmd.Flags().GetStringSlice("cors-allowed-origins")
	corsMethods, _ := cmd.Flags().GetStringSlice("cors-allowed-methods")
	corsHeaders, _ := cmd.Flags().GetStringSlice("cors-allowed-headers")

	if len(corsOrigins) > 0 || len(corsMethods) > 0 || len(corsHeaders) > 0 {
		return &gateway.CorsConfig{
			AccessControlAllowOrigin:  corsOrigins,
			AccessControlAllowMethods: corsMethods,
			AccessControlAllowHeaders: corsHeaders,
		}
	}
	return nil
}

func routeExecutionMode(mode string) gateway.WorkflowExecutionMode {
	switch mode {
	case "SYNC":
		return gateway.ExecutionModeSynchronous
	case "ASYNC":
		return gateway.ExecutionModeAsynchronous
	default:
		return ""
	}
}
