package main

import (
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/misfitdev/secureframe-slack-nag/internal/config"
	"github.com/misfitdev/secureframe-slack-nag/internal/nag"
	"github.com/misfitdev/secureframe-slack-nag/internal/notify"
	"github.com/misfitdev/secureframe-slack-nag/internal/secureframe"
)

// version is set at release time via -ldflags "-X main.version=...".
var version = "dev"

func run() error {
	var (
		configPath  = flag.String("config", "config.yaml", "Path to config file")
		dryRun      = flag.Bool("dry-run", true, "Preview only: no notifications")
		verbose     = flag.Bool("verbose", false, "Log every record returned from Secureframe")
		target      = flag.String("target", "all", "Resources to process: all | none | comma list of users,tests")
		output      = flag.String("output", "all", "Notification paths: all | none | comma list of dm,channel,admin")
		showVersion = flag.Bool("version", false, "Print version and exit")
	)
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: sf-nag [flags]\n\n")
		flag.VisitAll(func(f *flag.Flag) {
			fmt.Fprintf(os.Stderr, "  --%-20s %s\n", f.Name, f.Usage)
			if f.DefValue != "" && f.DefValue != "false" {
				fmt.Fprintf(os.Stderr, "  %-22s (default: %s)\n", "", f.DefValue)
			}
		})
	}
	flag.Parse()

	if *showVersion {
		fmt.Println(version)
		return nil
	}

	accessKey := os.Getenv("SECUREFRAME_ACCESS_KEY")
	secretKey := os.Getenv("SECUREFRAME_SECRET_KEY")
	slackToken := os.Getenv("SLACK_BOT_TOKEN")

	if accessKey == "" || secretKey == "" {
		return fmt.Errorf("SECUREFRAME_ACCESS_KEY and SECUREFRAME_SECRET_KEY must be set")
	}
	if slackToken == "" {
		return fmt.Errorf("SLACK_BOT_TOKEN must be set")
	}

	targets, err := nag.ParseSet(*target, []string{"users", "tests"})
	if err != nil {
		return fmt.Errorf("--target: %w", err)
	}
	outputs, err := nag.ParseSet(*output, []string{"dm", "channel", "admin"})
	if err != nil {
		return fmt.Errorf("--output: %w", err)
	}
	if len(targets) == 0 {
		log.Println("--target none: nothing to do")
		return nil
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}
	if err := cfg.Validate(); err != nil {
		return err
	}
	log.Printf("loaded config from %s", *configPath)

	return nag.Run(nag.Options{
		Config:   cfg,
		SF:       secureframe.New(accessKey, secretKey),
		Notifier: notify.New(slackToken, *dryRun),
		DryRun:   *dryRun,
		Verbose:  *verbose,
		Targets:  targets,
		Outputs:  outputs,
	})
}

func main() {
	if err := run(); err != nil {
		log.Fatalf("error: %v", err)
	}
}
