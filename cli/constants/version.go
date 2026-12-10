package constants

import (
	"fmt"
	"runtime"
	"runtime/debug"
	"strings"
	"text/template"
)

// userAgentProduct is the product name the CLI identifies itself with on API requests
const userAgentProduct = "openlane-cli"

var (
	// CLIVersion is the version of the application. Note that this is
	// set at compile time using ldflags.
	CLIVersion = "no-info"
	// VerboseCLIVersion is the verbose version of the application.
	// Note that this is set up at init time.
	VerboseCLIVersion = ""
)

type versionStruct struct {
	Version   string
	GoVersion string
	Time      string
	Commit    string
	OS        string
	Arch      string
	Modified  bool
}

const (
	verboseTemplate = `Version: {{.Version}}
Go Version: {{.GoVersion}}
Git Commit: {{.Commit}}
Commit Date: {{.Time}}
OS/Arch: {{.OS}}/{{.Arch}}
Dirty: {{.Modified}}`
)

// UserAgent is the User-Agent header value the CLI sends on API requests
func UserAgent() string {
	return fmt.Sprintf("%s/%s (%s) %s (%s)", userAgentProduct, CLIVersion, runtime.GOOS, runtime.GOARCH, runtime.Version())
}

func init() {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return
	}

	var vvs versionStruct

	vvs.Version = CLIVersion
	vvs.GoVersion = bi.GoVersion

	for _, kv := range bi.Settings {
		switch kv.Key {
		case "vcs.time":
			vvs.Time = kv.Value
		case "vcs.revision":
			vvs.Commit = kv.Value
		case "vcs.modified":
			vvs.Modified = kv.Value == "true"
		case "GOOS":
			vvs.OS = kv.Value
		case "GOARCH":
			vvs.Arch = kv.Value
		}
	}

	VerboseCLIVersion = vvs.String()
}

func (vvs *versionStruct) String() string {
	stringBuilder := &strings.Builder{}
	tmpl := template.Must(template.New("version").Parse(verboseTemplate))

	err := tmpl.Execute(stringBuilder, vvs)
	if err != nil {
		panic(err)
	}

	return stringBuilder.String()
}
