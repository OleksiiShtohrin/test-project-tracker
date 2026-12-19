package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/OleksiiShtohrin/test-project-tracker/pkg/apiclient"
)

type commonFlags struct {
	baseURL    string
	serverPort int
	token      string
	timeout    time.Duration
}

func bindCommonFlags(fs *flag.FlagSet) *commonFlags {
	cf := &commonFlags{}
	fs.StringVar(&cf.baseURL, "base-url", "http://127.0.0.1:8080", "API base URL")
	fs.IntVar(&cf.serverPort, "server-port", 0, "server port; overrides the port in --base-url")
	fs.StringVar(&cf.token, "token", os.Getenv("ACCESS_TOKEN"), "Bearer token (defaults to ACCESS_TOKEN env var)")
	fs.DurationVar(&cf.timeout, "timeout", 10*time.Second, "HTTP client timeout")
	return cf
}

func (cf *commonFlags) newClient() (*apiclient.Client, error) {
	rawURL := cf.baseURL
	if cf.serverPort > 0 {
		u, err := url.Parse(rawURL)
		if err != nil {
			return nil, fmt.Errorf("invalid --base-url: %w", err)
		}
		u.Host = fmt.Sprintf("%s:%d", u.Hostname(), cf.serverPort)
		rawURL = u.String()
	}
	return apiclient.New(rawURL, cf.token, cf.timeout), nil
}

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	cmd := os.Args[1]
	args := os.Args[2:]
	ctx := context.Background()

	var err error
	switch cmd {
	case "register":
		err = runRegister(ctx, args)
	case "users":
		err = runUsers(ctx, args)
	case "get":
		err = runGet(ctx, args)
	case "replace":
		err = runReplace(ctx, args)
	case "update":
		err = runUpdate(ctx, args)
	case "unregister":
		err = runUnregister(ctx, args)
	case "head":
		err = runHead(ctx, args)
	case "options":
		err = runOptions(ctx, args)
	case "health":
		err = runHealth(ctx, args)
	case "-h", "--help", "help":
		printUsage()
		return
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n", cmd)
		printUsage()
		os.Exit(1)
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println("Usage: client <command> [flags]")
	fmt.Println("Commands: register, users, get, replace, update, unregister, head, options, health")
}

func printJSON(v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(data))
	return nil
}

func readUserFile(path string) (apiclient.RegisterRequest, error) {
	if strings.TrimSpace(path) == "" {
		return apiclient.RegisterRequest{}, errors.New("--file is required")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return apiclient.RegisterRequest{}, fmt.Errorf("read file: %w", err)
	}
	var req apiclient.RegisterRequest
	if err := json.Unmarshal(data, &req); err != nil {
		return apiclient.RegisterRequest{}, fmt.Errorf("parse JSON file: %w", err)
	}
	return req, nil
}

func runRegister(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("register", flag.ContinueOnError)
	cf := bindCommonFlags(fs)
	filePath := fs.String("file", "", "JSON input file")
	if err := fs.Parse(args); err != nil {
		return err
	}

	req, err := readUserFile(*filePath)
	if err != nil {
		return err
	}
	client, err := cf.newClient()
	if err != nil {
		return err
	}
	user, err := client.Register(ctx, req)
	if err != nil {
		return err
	}
	return printJSON(user)
}

func runUsers(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("users", flag.ContinueOnError)
	cf := bindCommonFlags(fs)
	limit := fs.Int("limit", 20, "maximum number of users to return")
	offset := fs.Int("offset", 0, "number of users to skip")
	if err := fs.Parse(args); err != nil {
		return err
	}

	client, err := cf.newClient()
	if err != nil {
		return err
	}
	list, err := client.ListUsers(ctx, *limit, *offset)
	if err != nil {
		return err
	}
	return printJSON(list)
}

func runGet(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("get", flag.ContinueOnError)
	cf := bindCommonFlags(fs)
	userID := fs.String("user-id", "", "user UUID")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*userID) == "" {
		return errors.New("--user-id is required")
	}

	client, err := cf.newClient()
	if err != nil {
		return err
	}
	user, err := client.GetUser(ctx, *userID)
	if err != nil {
		return err
	}
	return printJSON(user)
}

func runReplace(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("replace", flag.ContinueOnError)
	cf := bindCommonFlags(fs)
	userID := fs.String("user-id", "", "user UUID")
	filePath := fs.String("file", "", "JSON input file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*userID) == "" {
		return errors.New("--user-id is required")
	}

	req, err := readUserFile(*filePath)
	if err != nil {
		return err
	}
	client, err := cf.newClient()
	if err != nil {
		return err
	}
	user, err := client.ReplaceUser(ctx, *userID, req)
	if err != nil {
		return err
	}
	return printJSON(user)
}

func runUpdate(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	cf := bindCommonFlags(fs)
	userID := fs.String("user-id", "", "user UUID")
	username := fs.String("username", "", "new username")
	email := fs.String("email", "", "new email")
	displayName := fs.String("display-name", "", "new display name")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*userID) == "" {
		return errors.New("--user-id is required")
	}

	// Only include fields explicitly provided on the CLI.
	var patch apiclient.PatchRequest
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "username":
			patch.Username = username
		case "email":
			patch.Email = email
		case "display-name":
			patch.DisplayName = displayName
		}
	})

	client, err := cf.newClient()
	if err != nil {
		return err
	}
	user, err := client.PatchUser(ctx, *userID, patch)
	if err != nil {
		return err
	}
	return printJSON(user)
}

func runUnregister(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("unregister", flag.ContinueOnError)
	cf := bindCommonFlags(fs)
	userID := fs.String("user-id", "", "user UUID")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*userID) == "" {
		return errors.New("--user-id is required")
	}

	client, err := cf.newClient()
	if err != nil {
		return err
	}
	if err := client.DeleteUser(ctx, *userID); err != nil {
		return err
	}
	fmt.Printf("User %s unregistered\n", *userID)
	return nil
}

func runHead(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("head", flag.ContinueOnError)
	cf := bindCommonFlags(fs)
	if err := fs.Parse(args); err != nil {
		return err
	}
	client, err := cf.newClient()
	if err != nil {
		return err
	}
	total, err := client.HeadUsers(ctx)
	if err != nil {
		return err
	}
	fmt.Println(total)
	return nil
}

func runOptions(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("options", flag.ContinueOnError)
	cf := bindCommonFlags(fs)
	if err := fs.Parse(args); err != nil {
		return err
	}
	client, err := cf.newClient()
	if err != nil {
		return err
	}
	allow, err := client.OptionsUsers(ctx)
	if err != nil {
		return err
	}
	fmt.Println(allow)
	return nil
}

func runHealth(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("health", flag.ContinueOnError)
	cf := bindCommonFlags(fs)
	if err := fs.Parse(args); err != nil {
		return err
	}
	client, err := cf.newClient()
	if err != nil {
		return err
	}
	health, err := client.Health(ctx)
	if err != nil {
		return err
	}
	return printJSON(health)
}