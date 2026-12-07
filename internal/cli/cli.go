package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	userdocs "github.com/tusk-framework/tusk-engine/docs"
	"github.com/tusk-framework/tusk-engine/internal/components"
	"github.com/tusk-framework/tusk-engine/internal/config"
	"github.com/tusk-framework/tusk-engine/internal/control"
	engine "github.com/tusk-framework/tusk-engine/internal/engine"
	"github.com/tusk-framework/tusk-engine/internal/metrics"
	"github.com/tusk-framework/tusk-engine/internal/roadrunner"
	engineRuntime "github.com/tusk-framework/tusk-engine/internal/runtime"
	"github.com/tusk-framework/tusk-engine/internal/toolchain"
)

// Run handles the command line arguments
func Run(args []string) {
	if len(args) < 2 {
		printHelp()
		return
	}

	// 1. Load Config
	cfg := config.LoadConfig()

	command := args[1]

	// 2. Check for built-in commands first (they take priority over scripts)
	switch command {
	case "start", "dev":
		// Both commands start the managed RoadRunner runtime.
		// "dev" is an alias for "start" to provide familiar npm/bun-style experience.
		if err := validateStartArgs(args[2:]); err != nil {
			log.Fatalf("Runtime failed: %v", err)
		}
		if err := runServerWithConfig(cfg); err != nil {
			log.Fatalf("Runtime failed: %v", err)
		}
	case "setup":
		if hasArg(args[2:], "--toolchain") {
			runToolchainSetup(cfg)
		} else {
			runSetup(cfg)
		}
	case "doctor":
		runDoctor(cfg, args[2:])
	case "toolchain":
		runToolchainCommand(cfg, args[2:])
	case "install":
		runInstall(cfg, args[2:])
	case "add":
		if len(args) < 3 {
			log.Fatalf("Usage: tusk add <package>")
		}
		runAdd(cfg, args[2:])
	case "remove":
		if len(args) < 3 {
			log.Fatalf("Usage: tusk remove <package>")
		}
		runRemove(cfg, args[2:])
	case "update":
		runUpdate(cfg, args[2:])
	case "init":
		runInit()
	case "run":
		// Explicit command to run scripts from tusk.json or composer.json
		// Usage: tusk run <script>
		if len(args) < 3 {
			log.Fatalf("Error: Script name required. Usage: tusk run <script>")
		}
		scriptName := args[2]
		if script, ok := cfg.Scripts[scriptName]; ok {
			runScript(cfg.ProjectRoot, script, args[3:])
		} else {
			log.Fatalf("Script '%s' not found in tusk.json or composer.json", scriptName)
		}
	case "help":
		printHelp()
	case "version", "--version", "-v":
		fmt.Printf("Tusk Engine %s\n", documentationVersion)
	case "docs":
		if err := runDocs(args[2:], os.Stdout, userdocs.UserGuide, documentationVersion); err != nil {
			log.Printf("Documentation command failed: %v", err)
		}
	default:
		// 3. Check for scripts (npm-style) if not a built-in command
		if script, ok := cfg.Scripts[command]; ok {
			runScript(cfg.ProjectRoot, script, args[2:])
			return
		}
		// 4. Proxy everything else to the PHP CLI
		proxyToPHPWithConfig(cfg, args[1:])
	}
}

// RunWithExitCode preserves Run's compatibility while allowing the binary to
// report explicit setup failures to CI and shell scripts.
func RunWithExitCode(args []string) int {
	if len(args) >= 2 && (args[1] == "version" || args[1] == "--version" || args[1] == "-v") {
		fmt.Printf("Tusk Engine %s\n", documentationVersion)
		return 0
	}
	if len(args) >= 2 && args[1] == "docs" {
		if err := runDocs(args[2:], os.Stdout, userdocs.UserGuide, documentationVersion); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return 0
	}
	if len(args) >= 2 && args[1] == "doctor" {
		cfg := config.LoadConfig()
		if err := runDoctorTo(cfg, args[2:], os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return 0
	}
	if len(args) >= 2 && args[1] == "toolchain" {
		cfg := config.LoadConfig()
		if err := runToolchainCommandTo(cfg, args[2:], os.Stdout, nil); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return 0
	}
	if len(args) >= 3 && args[1] == "setup" && hasArg(args[2:], "--toolchain") {
		cfg := config.LoadConfig()
		return runToolchainSetupCode(cfg, args[2:], os.Stdout, os.Stderr)
	}
	Run(args)
	return 0
}

func printHelp() {
	fmt.Println("Tusk Engine (v0.1)")
	fmt.Println("\nUsage:")
	fmt.Println("  tusk start                Start RoadRunner under Engine control")
	fmt.Println("  tusk dev                  Start RoadRunner (alias for start)")
	fmt.Println("  tusk setup                Verify and setup environment")
	fmt.Println("  tusk setup --toolchain    Provision an explicit verified toolchain")
	fmt.Println("  tusk doctor [--json]      Diagnose project entrypoint and toolchain")
	fmt.Println("  tusk toolchain list       Show the resolved project toolchain")
	fmt.Println("  tusk toolchain pin X@V    Pin a tool version in .tusk/toolchain.json")
	fmt.Println("  tusk init                 Initialize a new tusk.json file")
	fmt.Println("  tusk docs [topic]         Read the offline, version-matched user guide")
	fmt.Println("\nPackage Management:")
	fmt.Println("  tusk install              Install PHP dependencies")
	fmt.Println("  tusk add <package>        Add a PHP package")
	fmt.Println("  tusk remove <package>     Remove a PHP package")
	fmt.Println("  tusk update [package]     Update dependencies")
	fmt.Println("\nScript Runner:")
	fmt.Println("  tusk run <script>         Run a script from tusk.json or composer.json")
	fmt.Println("  tusk <script>             Run a script directly (shorthand)")
	fmt.Println("\nOther Commands:")
	fmt.Println("  tusk [command]            Run a framework command")
	fmt.Println("\nExamples:")
	fmt.Println("  tusk start                # Start the configured RoadRunner application")
	fmt.Println("  tusk dev                  # Same as start")
	fmt.Println("  tusk install              # Install dependencies from composer.json")
	fmt.Println("  tusk add symfony/console  # Add a package")
	fmt.Println("  tusk run test             # Run test script (explicit)")
	fmt.Println("  tusk test                 # Run test script (shorthand)")
}

func runSetup(cfg *config.Config) {
	fmt.Println("--- Tusk Environment Setup ---")
	runDoctor(cfg, nil)
}

func runToolchainSetup(cfg *config.Config) {
	if err := runToolchainSetupTo(cfg, nil, os.Stdout); err != nil {
		log.Printf("Toolchain setup failed: %v", err)
	}
}

func runToolchainCommand(cfg *config.Config, args []string) {
	if err := runToolchainCommandTo(cfg, args, os.Stdout, defaultDiagnose); err != nil {
		log.Printf("Toolchain command failed: %v", err)
	}
}

type diagnoseFunc func(*config.Config) (toolchain.Report, error)

type toolchainSetupDependencies struct {
	releaseVersion func() string
	digest         func() (string, error)
	verifier       func() (toolchain.CatalogVerifier, error)
	fetch          func(context.Context, string) ([]byte, error)
	provision      func(context.Context, *config.Config, toolchain.ProvisionOptions, string, toolchain.CatalogVerifier) (toolchain.SetupReport, error)
}

func defaultToolchainSetupDependencies() toolchainSetupDependencies {
	return toolchainSetupDependencies{
		releaseVersion: func() string { return documentationVersion },
		digest:         toolchain.OfficialCatalogDigest,
		verifier:       toolchain.OfficialCatalogVerifier,
		fetch: func(ctx context.Context, version string) ([]byte, error) {
			return toolchain.NewHTTPReleaseCatalogFetcher().Fetch(ctx, version)
		},
		provision: defaultProvisionVerifiedToolchain,
	}
}

func runToolchainCommandTo(cfg *config.Config, args []string, output io.Writer, diagnose diagnoseFunc) error {
	if len(args) == 0 || args[0] == "list" {
		return runDoctorToWith(cfg, args[1:], output, diagnose)
	}
	if args[0] != "pin" || len(args) != 2 {
		return fmt.Errorf("usage: tusk toolchain list [--json] | tusk toolchain pin <tool>@<version>")
	}

	name, version, err := toolchain.ParsePin(args[1])
	if err != nil {
		return err
	}
	if _, err := toolchain.Pin(cfg.ProjectRoot, name, version); err != nil {
		return fmt.Errorf("failed to pin toolchain: %w", err)
	}
	_, err = fmt.Fprintf(output, "Pinned %s@%s in .tusk/toolchain.json\n", name, version)
	return err
}

func hasArg(args []string, wanted string) bool {
	for _, arg := range args {
		if arg == wanted {
			return true
		}
	}
	return false
}

func runDoctor(cfg *config.Config, args []string) {
	if err := runDoctorTo(cfg, args, os.Stdout); err != nil {
		log.Printf("Toolchain diagnosis failed: %v", err)
	}
}

func runDoctorTo(cfg *config.Config, args []string, output io.Writer) error {
	return runDoctorToWith(cfg, args, output, defaultDiagnose)
}

func runDoctorToWith(cfg *config.Config, args []string, output io.Writer, diagnose diagnoseFunc) error {
	jsonOutput, err := parseDoctorArgs(args)
	if err != nil {
		return err
	}
	report, err := diagnose(cfg)
	diagnoseErr := err
	project, err := detectProject(cfg.ProjectRoot)
	if err != nil {
		if diagnoseErr != nil {
			return errors.Join(diagnoseErr, err)
		}
		return err
	}

	if jsonOutput {
		data, err := json.MarshalIndent(struct {
			toolchain.Report
			Project        projectDiagnosis `json:"project"`
			ToolchainError string           `json:"toolchain_error,omitempty"`
		}{report, project, errorString(diagnoseErr)}, "", "  ")
		if err != nil {
			return fmt.Errorf("encode toolchain report: %w", err)
		}
		_, err = fmt.Fprintln(output, string(data))
		return err
	}

	_, _ = fmt.Fprintf(output, "Project Root: %s\n", report.ProjectRoot)
	_, _ = fmt.Fprintf(output, "Manifest: %s\n\n", report.ManifestPath)
	for _, tool := range report.Tools {
		if tool.Available {
			_, _ = fmt.Fprintf(output, "%-10s %-17s %s (%s)\n", tool.Name, tool.Status, tool.Path, tool.Source)
			continue
		}
		_, _ = fmt.Fprintf(output, "%-10s %-17s %s\n", tool.Name, tool.Status, tool.Error)
	}
	if diagnoseErr != nil {
		_, _ = fmt.Fprintf(output, "\nToolchain diagnosis error: %v\n", diagnoseErr)
	}
	if report.Ready {
		_, err = fmt.Fprintln(output, "\nToolchain is ready.")
	} else {
		_, err = fmt.Fprintln(output, "\nToolchain is incomplete. Install the missing tools or add project-local paths to .tusk/toolchain.json.")
	}
	if err != nil {
		return err
	}
	projectErr := writeProjectDiagnosis(output, project)
	if diagnoseErr != nil {
		return errors.Join(diagnoseErr, projectErr)
	}
	return projectErr
}

func errorString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func defaultDiagnose(cfg *config.Config) (toolchain.Report, error) {
	return toolchain.Diagnose(toolchain.DiagnosticOptions{
		Root: cfg.ProjectRoot,
		Overrides: map[toolchain.ToolName]string{
			toolchain.PHP: cfg.PhpBinary,
		},
	})
}

func parseDoctorArgs(args []string) (bool, error) {
	jsonOutput := false
	for _, arg := range args {
		switch arg {
		case "--json":
			jsonOutput = true
		default:
			return false, fmt.Errorf("unknown doctor flag %q", arg)
		}
	}
	return jsonOutput, nil
}

func parseToolchainSetupArgs(args []string) (toolchain.ProvisionOptions, error) {
	options := toolchain.ProvisionOptions{}
	for _, arg := range args {
		switch arg {
		case "--toolchain":
			// setup dispatches through this parser after selecting the
			// toolchain mode. Accept the mode selector here so the documented
			// command `tusk setup --toolchain` reaches provisioning.
		case "--offline":
			options.Offline = true
		default:
			return options, fmt.Errorf("unknown toolchain setup flag %q", arg)
		}
	}
	return options, nil
}

func runToolchainSetupTo(cfg *config.Config, args []string, output io.Writer) error {
	return runToolchainSetupToWith(cfg, args, output, defaultToolchainSetupDependencies())
}

func runToolchainSetupToWith(cfg *config.Config, args []string, output io.Writer, dependencies toolchainSetupDependencies) error {
	options, err := parseToolchainSetupArgs(args)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintln(output, "--- Tusk Toolchain Setup ---")
	if options.Offline {
		_, _ = fmt.Fprintln(output, "Offline mode enabled; network access is disabled.")
	}
	catalogPath := filepath.Join(cfg.ProjectRoot, ".tusk", "toolchain.catalog.json")
	manifest, err := toolchain.LoadManifest(cfg.ProjectRoot)
	if err != nil {
		return err
	}
	if err := manifest.Validate(); err != nil {
		return err
	}
	requests, err := toolchain.SetupRequests(manifest)
	if err != nil {
		return err
	}
	if len(requests) == 0 {
		_, err := fmt.Fprintln(output, "No pinned project-local tools require provisioning.")
		return err
	}
	if dependencies.digest == nil || dependencies.verifier == nil || dependencies.provision == nil {
		return fmt.Errorf("toolchain setup dependencies are incomplete")
	}
	digest, err := dependencies.digest()
	if err != nil {
		return fmt.Errorf("official catalog release binding unavailable: %w", err)
	}
	verifier, err := dependencies.verifier()
	if err != nil {
		return fmt.Errorf("trusted catalog verification unavailable: %w", err)
	}
	if options.Offline {
		if _, err := toolchain.LoadOfficialReleaseCatalog(catalogPath, verifier, digest); err != nil {
			return fmt.Errorf("offline trusted catalog unavailable or invalid at %s: %w", catalogPath, err)
		}
	} else {
		if dependencies.releaseVersion == nil || dependencies.fetch == nil {
			return fmt.Errorf("online toolchain setup dependencies are incomplete")
		}
		version, err := toolchain.NormalizeReleaseVersion(dependencies.releaseVersion())
		if err != nil {
			return fmt.Errorf("cannot determine stable Engine release for catalog: %w", err)
		}
		data, err := dependencies.fetch(context.Background(), version)
		if err != nil {
			return fmt.Errorf("fetch official toolchain catalog for Engine %s: %w", version, err)
		}
		if err := toolchain.VerifyOfficialReleaseCatalog(data, verifier, digest); err != nil {
			return err
		}
		if err := toolchain.WriteCatalogAtomic(cfg.ProjectRoot, data); err != nil {
			return fmt.Errorf("cache verified toolchain catalog: %w", err)
		}
	}
	report, err := dependencies.provision(context.Background(), cfg, options, digest, verifier)
	if err != nil {
		return err
	}
	for _, result := range report.Provision.Results {
		if result.Status != toolchain.StatusProvisioned {
			continue
		}
		_, _ = fmt.Fprintf(output, "Provisioned %s@%s -> %s\n", result.Name, result.Version, result.Path)
	}
	_, err = fmt.Fprintln(output, "Toolchain setup complete.")
	return err
}

func defaultProvisionVerifiedToolchain(ctx context.Context, cfg *config.Config, options toolchain.ProvisionOptions, digest string, verifier toolchain.CatalogVerifier) (toolchain.SetupReport, error) {
	service := toolchain.SetupService{
		Root:                  cfg.ProjectRoot,
		CatalogPath:           filepath.Join(cfg.ProjectRoot, ".tusk", "toolchain.catalog.json"),
		Verifier:              verifier,
		ExpectedCatalogSHA256: digest,
		Downloader:            toolchain.HTTPDownloader{Timeout: 5 * time.Minute},
	}
	return service.Run(ctx, options)
}

func runToolchainSetupCode(cfg *config.Config, args []string, output, errorsOutput io.Writer) int {
	if err := runToolchainSetupTo(cfg, args, output); err != nil {
		_, _ = fmt.Fprintln(errorsOutput, err)
		return 1
	}
	return 0
}

func validateStartArgs(args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("custom worker arguments are no longer supported; add bootstrap/app.php from the modern project skeleton and run `tusk start`")
	}
	return nil
}

func validateBootstrap(cfg *config.Config) error {
	return validateBootstrapWithTimeout(cfg, 5*time.Second)
}

func validateBootstrapWithTimeout(cfg *config.Config, timeout time.Duration) error {
	path := filepath.Join(cfg.ProjectRoot, "bootstrap", "app.php")
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return fmt.Errorf("application bootstrap required at %s; run `tusk doctor` for project diagnostics, `tusk init` for a new project, or add bootstrap/app.php before `tusk start`", path)
	}
	resultDir, err := os.MkdirTemp("", "tusk-bootstrap-validation-*")
	if err != nil {
		return fmt.Errorf("create bootstrap validation directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(resultDir) }()
	resultPath := filepath.Join(resultDir, "result")

	phpCode := `$application = null;
$completed = false;
$resultPath = getenv('TUSK_BOOTSTRAP_RESULT');
register_shutdown_function(function () use (&$application, &$completed, $resultPath) {
    if ($completed) {
        return;
    }
    $type = $application === null ? 'none' : get_debug_type($application);
    @file_put_contents($resultPath, 'invalid:' . $type);
});
require 'vendor/autoload.php';
$application = require 'bootstrap/app.php';
if (!$application instanceof \Tusk\Foundation\Application) {
    @file_put_contents($resultPath, 'invalid:' . get_debug_type($application));
    $completed = true;
    exit(78);
}
@file_put_contents($resultPath, 'valid');
$completed = true;`
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	command := exec.CommandContext(ctx, cfg.PhpBinary, "-r", phpCode)
	command.WaitDelay = 250 * time.Millisecond
	command.Dir = cfg.ProjectRoot
	command.Env = append(os.Environ(), "TUSK_BOOTSTRAP_RESULT="+resultPath)
	output, err := command.CombinedOutput()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("validate %s timed out after %s", path, timeout)
	}
	status, readErr := os.ReadFile(resultPath)
	statusText := strings.TrimSpace(string(status))
	if strings.HasPrefix(statusText, "invalid:") {
		typeName := strings.TrimPrefix(statusText, "invalid:")
		if typeName == "none" || typeName == "" {
			return fmt.Errorf("%s did not return a Tusk\\Foundation\\Application instance", path)
		}
		return fmt.Errorf("%s returned %s; expected Tusk\\Foundation\\Application", path, typeName)
	}
	if statusText != "valid" {
		if readErr != nil && !os.IsNotExist(readErr) {
			return fmt.Errorf("validate %s: read result: %w", path, readErr)
		}
		if strings.TrimSpace(string(output)) != "" {
			return fmt.Errorf("validate %s: %s", path, strings.TrimSpace(string(output)))
		}
		if err != nil {
			return fmt.Errorf("validate %s: %w", path, err)
		}
		return fmt.Errorf("%s did not return a Tusk\\Foundation\\Application instance", path)
	}
	if err != nil {
		return fmt.Errorf("validate %s: %s: %w", path, strings.TrimSpace(string(output)), err)
	}
	return nil
}

func stopManagedRuntime(manager *engineRuntime.Manager, stopControl func(context.Context) error) (bool, error) {
	shutdownContext, cancelShutdown := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelShutdown()
	managerErr := manager.Stop(shutdownContext)
	var controlErr error
	if stopControl != nil {
		controlErr = stopControl(shutdownContext)
	}
	if managerErr != nil {
		stopErr := fmt.Errorf("stop RoadRunner: %w", managerErr)
		if controlErr != nil {
			stopErr = errors.Join(stopErr, fmt.Errorf("stop control server: %w", controlErr))
		}
		return false, stopErr
	}
	if controlErr != nil {
		return true, fmt.Errorf("stop control server: %w", controlErr)
	}
	return true, nil
}

func runServerWithConfig(cfg *config.Config) error {
	return runServerWithConfigUsing(cfg, engineRuntime.ExecProcessFactory{Stdout: os.Stdout, Stderr: os.Stderr}, toolchain.ResolveExecutable)
}

func runServerWithConfigUsing(cfg *config.Config, factory engineRuntime.ProcessFactory, resolve func(string, toolchain.ToolName) (toolchain.Tool, error)) (result error) {
	if cfg == nil {
		return fmt.Errorf("configuration is required")
	}
	if err := cfg.Control.Validate(); err != nil {
		return fmt.Errorf("invalid control configuration: %w", err)
	}
	if err := cfg.Runtime.Validate(); err != nil {
		return fmt.Errorf("invalid runtime configuration: %w", err)
	}
	registry, err := newComponentRegistry()
	if err != nil {
		return fmt.Errorf("initialize component registry: %w", err)
	}
	if err := validateBootstrap(cfg); err != nil {
		return err
	}

	resolved, err := resolve(cfg.ProjectRoot, toolchain.RoadRunner)
	if err != nil {
		return fmt.Errorf("resolve RoadRunner: %w", err)
	}
	worker, err := engineRuntime.WriteWorker(cfg.ProjectRoot)
	if err != nil {
		return fmt.Errorf("create generated worker: %w", err)
	}
	cleanupAllowed := true
	defer func() {
		if !cleanupAllowed {
			return
		}
		if cleanupErr := worker.Cleanup(); cleanupErr != nil {
			result = errors.Join(result, fmt.Errorf("clean generated worker: %w", cleanupErr))
		}
	}()
	projectConfig := *cfg
	projected, err := roadrunner.Project(&projectConfig)
	if err != nil {
		return fmt.Errorf("project RoadRunner configuration: %w", err)
	}
	configFile, err := engineRuntime.NewConfigFile(cfg.ProjectRoot, projected)
	if err != nil {
		return err
	}
	defer func() {
		if cleanupAllowed {
			if cleanupErr := configFile.Cleanup(); cleanupErr != nil {
				result = errors.Join(result, fmt.Errorf("clean RoadRunner config: %w", cleanupErr))
			}
		}
	}()
	var ingest *control.ResilienceIngestServer
	var processEnv []string
	if cfg.Control.Enabled {
		ingest, err = control.NewResilienceIngestServer()
		if err != nil {
			return fmt.Errorf("bind private resilience receiver: %w", err)
		}
		defer func() {
			shutdownContext, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if stopErr := ingest.Stop(shutdownContext); stopErr != nil {
				result = errors.Join(result, fmt.Errorf("stop private resilience receiver: %w", stopErr))
			}
		}()
		processEnv = []string{
			"TUSK_ENGINE_RESILIENCE_DIAGNOSTICS_URL=" + ingest.URL(),
			"TUSK_ENGINE_RESILIENCE_DIAGNOSTICS_TOKEN=" + ingest.Token(),
		}
	}

	manager := engineRuntime.NewManager(
		factory,
		engineRuntime.ProcessSpec{
			Binary:         resolved.Path,
			Args:           []string{"serve", "-c", configFile.Path},
			ReloadArgs:     []string{"reset", "-c", configFile.Path},
			Dir:            cfg.ProjectRoot,
			Env:            processEnv,
			DesiredWorkers: cfg.WorkerCount,
		},
	)
	metricsHandler := metrics.NewHandler("http://" + cfg.Runtime.MetricsAddress + "/metrics")
	controlFactory := func(descriptors []components.Descriptor) (engine.ControlPlane, error) {
		return control.NewServer(cfg.Control, manager, control.Metadata{
			EngineName:     "tusk-engine",
			Version:        documentationVersion,
			GoVersion:      runtime.Version(),
			OS:             runtime.GOOS,
			Arch:           runtime.GOARCH,
			WorkerCount:    cfg.WorkerCount,
			TimeoutSeconds: cfg.Timeout,
			Capabilities:   []string{"roadrunner", "persistent-workers", "metrics"},
			Components:     descriptors,
			Resilience:     ingest,
		}, metricsHandler)
	}
	app, err := engine.NewFromConfig(cfg, engine.Options{
		Registry:            registry,
		Runtime:             manager,
		Probe:               engineRuntime.NewHTTPReadinessProbe(cfg.Runtime.StatusAddress),
		ProbeInterval:       cfg.Runtime.ProbeInterval,
		StartupTimeout:      cfg.Runtime.StartupTimeout,
		ControlFactory:      controlFactory,
		ControlReadyTimeout: 5 * time.Second,
	})
	if err != nil {
		return err
	}
	if _, err := app.Start(context.Background()); err != nil {
		return fmt.Errorf("RoadRunner startup failed: %w", err)
	}
	defer func() {
		shutdownContext, cancelShutdown := context.WithTimeout(context.Background(), 10*time.Second)
		if stopErr := app.Stop(shutdownContext); stopErr != nil {
			cleanupAllowed = false
			result = errors.Join(result, stopErr)
		}
		cancelShutdown()
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(stop)
	for {
		select {
		case <-stop:
			log.Println("Shutting down gracefully...")
			log.Println("Server stopped.")
			return nil
		case err := <-app.ControlErrors():
			if err == nil {
				return fmt.Errorf("control server stopped unexpectedly")
			}
			return fmt.Errorf("control server failed: %w", err)
		default:
			if app.Snapshot().EngineState == control.EngineFailed {
				return fmt.Errorf("RoadRunner failed")
			}
			time.Sleep(25 * time.Millisecond)
		}
	}
}

func newComponentRegistry() (*components.Registry, error) {
	return components.NewRegistry(components.DefaultRegistrations()...)
}

func buildScriptCommand(goos, projectRoot, script string, extraArgs []string) (*exec.Cmd, error) {
	var cmd *exec.Cmd
	if goos == "windows" {
		fullCommand := script
		if len(extraArgs) > 0 {
			escaped := make([]string, 0, len(extraArgs))
			for _, arg := range extraArgs {
				safeArg, err := escapeWindowsCmdArg(arg)
				if err != nil {
					return nil, err
				}
				escaped = append(escaped, safeArg)
			}
			fullCommand += " " + strings.Join(escaped, " ")
		}
		cmd = exec.Command("cmd", "/C", fullCommand)
	} else if len(extraArgs) > 0 {
		cmdArgs := append([]string{"-c", script + ` "$@"`, "--"}, extraArgs...)
		cmd = exec.Command("sh", cmdArgs...)
	} else {
		cmd = exec.Command("sh", "-c", script)
	}

	if projectRoot != "" {
		cmd.Dir = projectRoot
	}
	return cmd, nil
}

func escapeWindowsCmdArg(arg string) (string, error) {
	if strings.ContainsAny(arg, "\r\n\x00") {
		return "", fmt.Errorf("script argument contains unsupported control characters")
	}
	var b strings.Builder
	b.Grow(len(arg) + 4)
	for i := 0; i < len(arg); i++ {
		c := arg[i]
		switch c {
		case '^', '&', '|', '<', '>', '(', ')', '!', '"', '%', ' ', '\t':
			b.WriteByte('^')
			b.WriteByte(c)
		default:
			b.WriteByte(c)
		}
	}
	return b.String(), nil
}

func runScript(projectRoot, script string, extraArgs []string) {
	if len(extraArgs) > 0 {
		fmt.Printf("> %s (%d args)\n", script, len(extraArgs))
	} else {
		fmt.Printf("> %s\n", script)
	}

	cmd, err := buildScriptCommand(runtime.GOOS, projectRoot, script, extraArgs)
	if err != nil {
		log.Fatalf("Script failed: %v", err)
	}

	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		if exitError, ok := err.(*exec.ExitError); ok {
			os.Exit(exitError.ExitCode())
		}
		log.Fatalf("Script failed: %v", err)
	}
}

func proxyToPHPWithConfig(cfg *config.Config, args []string) {
	if err := runFrameworkCommand(cfg, args, os.Stdin, os.Stdout, os.Stderr); err != nil {
		var exitError *exec.ExitError
		if errors.As(err, &exitError) {
			os.Exit(exitError.ExitCode())
		}
		log.Fatalf("Framework command failed: %v", err)
	}
}

// runInit creates a new tusk.json file
func runInit() {
	if _, err := os.Stat("tusk.json"); err == nil {
		fmt.Println("tusk.json already exists")
		return
	}

	// Check if composer.json exists
	hasComposer := false
	if _, err := os.Stat("composer.json"); err == nil {
		hasComposer = true
		fmt.Println("Found composer.json - will merge configuration")
	}

	cfg := config.DefaultConfig()
	if hasComposer {
		// Load from composer.json
		cfg = config.LoadConfig()
	}

	// Write tusk.json
	data, err := json.MarshalIndent(cfg, "", "    ")
	if err != nil {
		log.Fatalf("Failed to create tusk.json: %v", err)
	}

	if err := os.WriteFile("tusk.json", data, 0644); err != nil {
		log.Fatalf("Failed to write tusk.json: %v", err)
	}

	fmt.Println("Created tusk.json successfully!")
}

// runInstall installs PHP dependencies using composer
func runInstall(cfg *config.Config, args []string) {
	fmt.Println("Installing PHP dependencies...")
	cmd := composerCommand(cfg, append([]string{"install"}, args...))
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		log.Fatalf("Failed to install dependencies: %v", err)
	}

	fmt.Println("Dependencies installed successfully!")
}

// runAdd adds a PHP package
func runAdd(cfg *config.Config, packages []string) {
	fmt.Printf("Adding package(s): %s\n", strings.Join(packages, ", "))
	cmd := composerCommand(cfg, append([]string{"require"}, packages...))
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		log.Fatalf("Failed to add package: %v", err)
	}

	fmt.Println("Package(s) added successfully!")
}

// runRemove removes a PHP package
func runRemove(cfg *config.Config, packages []string) {
	fmt.Printf("Removing package(s): %s\n", strings.Join(packages, ", "))
	cmd := composerCommand(cfg, append([]string{"remove"}, packages...))
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		log.Fatalf("Failed to remove package: %v", err)
	}

	fmt.Println("Package(s) removed successfully!")
}

// runUpdate updates PHP dependencies
func runUpdate(cfg *config.Config, packages []string) {
	if len(packages) == 0 {
		fmt.Println("Updating all PHP dependencies...")
	} else {
		fmt.Printf("Updating package(s): %s\n", strings.Join(packages, ", "))
	}

	cmd := composerCommand(cfg, append([]string{"update"}, packages...))
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		log.Fatalf("Failed to update dependencies: %v", err)
	}

	fmt.Println("Dependencies updated successfully!")
}

func composerCommand(cfg *config.Config, args []string) *exec.Cmd {
	report, err := defaultDiagnose(cfg)
	if err != nil {
		log.Fatalf("Unable to resolve Composer toolchain: %v", err)
	}
	cmd, err := buildToolchainCommand(cfg, report, toolchain.Composer, args)
	if err != nil {
		log.Fatalf("Unable to resolve Composer toolchain: %v", err)
	}
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd
}
