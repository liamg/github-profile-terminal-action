package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"time"

	"github.com/liamg/github-profile-terminal-action/config"
	"github.com/liamg/github-profile-terminal-action/profile"
)

const outputDir = "."

func main() {

	conf, err := config.Derive()
	if err != nil {
		fail("Configuration error: %s", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	if err := profile.New(conf).Generate(ctx, outputDir); err != nil {
		fail("Failed to generate profile: %s", err)
	}

	// the old terminal gif is no longer used
	_ = os.Remove("os.gif")

	if os.Getenv("PROFILE_DRY_RUN") != "" {
		fmt.Println("Dry run: not committing.")
		return
	}

	// the workspace is owned by a different user to the container
	_ = run("git", "config", "--global", "--add", "safe.directory", "*")

	if err := run("git", "add", "-A"); err != nil {
		fail("failed to add files to git: %s", err)
	}

	if exec.Command("git", "diff", "--cached", "--quiet").Run() == nil {
		fmt.Println("No changes to commit.")
		return
	}

	if err := run("git", "-c", "user.name=github-actions[bot]", "-c", "user.email=41898282+github-actions[bot]@users.noreply.github.com", "commit", "-m", "Update profile"); err != nil {
		fail("failed to commit files to git: %s", err)
	}

	if err := run("git", "push"); err != nil {
		fail("failed to push files to git: %s", err)
	}
}

func fail(format string, args ...interface{}) {
	_, _ = fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}

func run(cmd string, args ...string) error {
	c := exec.Command(cmd, args...)
	c.Stderr = os.Stderr
	c.Stdout = os.Stdout
	return c.Run()
}
