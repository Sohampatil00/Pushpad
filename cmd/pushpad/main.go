package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: pushpad projects | deploy PROJECT SHA | logs ID | runtime-logs ID | cancel ID | rollback ID")
	}
	path, method, body := "projects", "GET", ""
	switch args[0] {
	case "projects":
	case "deploy":
		if len(args) != 3 {
			return fmt.Errorf("deploy requires project ID and SHA")
		}
		path += "/" + url.PathEscape(args[1]) + "/deployments"
		method = "POST"
		payload, _ := json.Marshal(map[string]string{"commit_sha": args[2]})
		body = string(payload)
	case "logs", "runtime-logs", "cancel", "rollback":
		if len(args) != 2 {
			return fmt.Errorf("deployment ID required")
		}
		path = "deployments/" + url.PathEscape(args[1]) + "/" + args[0]
		if args[0] == "cancel" || args[0] == "rollback" {
			method = "POST"
		}
	default:
		return fmt.Errorf("unknown command")
	}
	req, err := http.NewRequest(method, "http://127.0.0.1:8080/api/v1/"+path, strings.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if _, err = io.Copy(os.Stdout, resp.Body); err != nil {
		return err
	}
	if resp.StatusCode >= 400 {
		return fmt.Errorf("API returned %s", resp.Status)
	}
	return nil
}
