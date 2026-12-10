package setup

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"

	"github.com/AlfrescoLabs/openarch-app/internal/output"
	"github.com/AlfrescoLabs/openarch-app/internal/stack"
)

// The connector types that a setup can run, as upstream names them in
// CONNECTOR_SOURCE_TYPE.
const (
	cmisType       = "cmis"
	filesystemType = "filesystem"
)

// FirstConnectorService is the upstream ingester of a connector source. It
// runs the first connector source of a setup; every other source runs in a
// copy of it.
const FirstConnectorService = "plugin-batch-ingester"

// Connector is one connector source of a setup in openarch-app.yaml. Its
// service and port are given out once, at init, so they stay the same when
// the list changes. The secrets of a CMIS source are in .env.local, under
// keys of its id (see sourceKey).
type Connector struct {
	// Type is cmis or filesystem.
	Type string `yaml:"type" json:"type"`
	// ID is the source id: the connector stores it in cin_sourceId.
	ID string `yaml:"id" json:"id"`
	// Source is the folder of a filesystem source, or the CMIS_URL of a CMIS
	// source.
	Source  string `yaml:"source" json:"source"`
	Port    int    `yaml:"port" json:"port"`
	Service string `yaml:"service" json:"service"`
	// Readers are the users who can read the files of a filesystem source.
	// Everyone lets every user read them.
	Readers  []string `yaml:"readers,omitempty" json:"readers,omitempty"`
	Everyone bool     `yaml:"everyone,omitempty" json:"everyone,omitempty"`
}

// suffix returns the part of the service name after the upstream one, which
// also names the jar and state volumes of the source. It is empty for the
// upstream ingester.
func (c Connector) suffix() string {
	return strings.TrimPrefix(strings.TrimPrefix(c.Service, FirstConnectorService), "-")
}

// SourcesFile is the file of 'init --sources': the list of connector sources.
type SourcesFile struct {
	Sources []SourceSpec `yaml:"sources"`
}

// SourceSpec is one entry of a sources file.
type SourceSpec struct {
	Type string `yaml:"type"`
	ID   string `yaml:"id"`
	// Env is the file with the settings of a CMIS source: the same keys as
	// --cmis-env.
	Env string `yaml:"env,omitempty"`
	// Path is the folder of a filesystem source.
	Path     string   `yaml:"path,omitempty"`
	Readers  []string `yaml:"readers,omitempty"`
	Everyone bool     `yaml:"everyone,omitempty"`
}

// sourceIDPattern is the form of a source id. It goes into service and
// volume names, and into the .env.local keys of the source.
var sourceIDPattern = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)

// reservedIDs would give a volume name that upstream already uses
// (connector-state-data).
var reservedIDs = []string{"data"}

// sourcesHint is the hint of most errors in a sources file.
const sourcesHint = "See the sources file example in the README: each source has a type (cmis or filesystem) and an id."

// ReadSourcesFile reads and checks the sources file at path: the types, the
// ids and the fields of each type, and the limits of a setup. Relative paths
// in it start at the folder of the file, and ~ is the home folder. It does
// not look at the folders and files that the sources name: init does that.
func ReadSourcesFile(path string) (SourcesFile, error) {
	var f SourcesFile
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return f, output.Usage(fmt.Sprintf("--sources %s does not exist", path), "")
	}
	if err != nil {
		return f, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&f); err != nil {
		return f, output.Usage(fmt.Sprintf("cannot read --sources %s: %v", path, err), sourcesHint)
	}
	if len(f.Sources) == 0 {
		return f, output.Usage(fmt.Sprintf("--sources %s has no sources", path), sourcesHint)
	}
	if len(f.Sources) > stack.MaxConnectors {
		return f, output.Usage(fmt.Sprintf("--sources %s has %d sources, at most %d work", path, len(f.Sources), stack.MaxConnectors),
			fmt.Sprintf("Each source runs an ingester on a port of its own, from %d to %d.", stack.ConnectorPort, stack.ConnectorPort+stack.MaxConnectors-1))
	}
	base, err := filepath.Abs(filepath.Dir(path))
	if err != nil {
		return f, err
	}
	seen := map[string]bool{}
	cmis := ""
	for i := range f.Sources {
		s := &f.Sources[i]
		if !sourceIDPattern.MatchString(s.ID) {
			return f, output.Usage(fmt.Sprintf("invalid source id %q", s.ID), "Use 1 to 40 characters: a-z, 0-9 and -.")
		}
		if slices.Contains(reservedIDs, s.ID) {
			return f, output.Usage(fmt.Sprintf("the source id %s is reserved", s.ID), "Use another id.")
		}
		if seen[s.ID] {
			return f, output.Usage(fmt.Sprintf("the source id %s is used twice", s.ID), "Give each source an id of its own.")
		}
		seen[s.ID] = true
		switch s.Type {
		case cmisType:
			if cmis != "" {
				return f, output.Usage(fmt.Sprintf("sources %s and %s are both CMIS, at most one works", cmis, s.ID),
					"The RAG service has one CMIS login for its callers, so two CMIS repositories do not work in one setup.")
			}
			cmis = s.ID
			if s.Env == "" {
				return f, output.Usage(fmt.Sprintf("source %s needs env", s.ID), "Name the file with the CMIS settings, the same keys as --cmis-env.")
			}
			if s.Path != "" || len(s.Readers) > 0 || s.Everyone {
				return f, output.Usage(fmt.Sprintf("source %s is CMIS: path, readers and everyone are for a filesystem source", s.ID),
					"The readers of each CMIS document come from its CMIS permissions.")
			}
			if s.Env, err = sourcePath(base, s.Env); err != nil {
				return f, err
			}
		case filesystemType:
			if s.Path == "" {
				return f, output.Usage(fmt.Sprintf("source %s needs path", s.ID), "Name the folder of this machine to read.")
			}
			if s.Env != "" {
				return f, output.Usage(fmt.Sprintf("source %s is a filesystem source: env is for a CMIS source", s.ID), "")
			}
			if err := checkReaders(s.ID, s.Readers, s.Everyone); err != nil {
				return f, err
			}
			if s.Path, err = sourcePath(base, s.Path); err != nil {
				return f, err
			}
		default:
			return f, output.Usage(fmt.Sprintf("source %s has type %q", s.ID, s.Type), "Use cmis or filesystem.")
		}
	}
	return f, nil
}

// sourcePath makes p absolute: ~ starts at the home folder, and a relative
// path at base.
func sourcePath(base, p string) (string, error) {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		p = filepath.Join(home, p[1:])
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(base, p)
	}
	return filepath.Clean(p), nil
}

// readerProblem returns why r is not a reader name, or empty.
func readerProblem(r string) string {
	bad := r == "" || len(r) > maxReaderLength || strings.ContainsAny(r, ",'\"") ||
		strings.ContainsFunc(r, func(c rune) bool { return unicode.IsSpace(c) || unicode.IsControl(c) })
	switch {
	case bad:
		return "invalid"
	case strings.HasPrefix(strings.ToUpper(r), "GROUP_"):
		return "group"
	}
	return ""
}

// checkReaders checks the readers of the filesystem source id.
func checkReaders(id string, readers []string, everyone bool) error {
	switch {
	case len(readers) > 0 && everyone:
		return output.Usage(fmt.Sprintf("source %s: readers and everyone cannot be combined", id), "")
	case len(readers) == 0 && !everyone:
		return output.Usage(fmt.Sprintf("source %s needs readers or everyone: true", id),
			"Name the users who can read the files, for example readers: [jim]. With everyone: true, every user who can log in reads them.")
	}
	for _, r := range readers {
		switch readerProblem(r) {
		case "invalid":
			return output.Usage(fmt.Sprintf("source %s: invalid reader %q", id, r), fmt.Sprintf("Use a user name of 1 to %d characters, with no space, comma or quote.", maxReaderLength))
		case "group":
			return output.Usage(fmt.Sprintf("source %s: reader %s is a group", id, r),
				"The RAG service does not look up groups for the filesystem source. Name each user instead.")
		}
	}
	return nil
}

// assignConnectors gives each source of f its service and port, in list
// order. The first source runs in the upstream ingester on 9096, as in every
// setup. With a CMIS source first, the first folder runs in
// plugin-batch-ingester-filesystem, as in a setup of --cmis-env and
// --filesystem. Every other source runs in plugin-batch-ingester-<id>. The
// ports are the lowest free ones from 9096.
func assignConnectors(f SourcesFile) ([]Connector, error) {
	var list []Connector
	byService := map[string]string{}
	secondFree := len(f.Sources) > 0 && f.Sources[0].Type == cmisType
	for i, s := range f.Sources {
		c := Connector{Type: s.Type, ID: s.ID, Source: s.Path, Port: stack.ConnectorPort + i, Readers: s.Readers, Everyone: s.Everyone}
		switch {
		case i == 0:
			c.Service = FirstConnectorService
		case secondFree && s.Type == filesystemType:
			c.Service = SecondConnectorService
			secondFree = false
		default:
			c.Service = FirstConnectorService + "-" + s.ID
		}
		if other, ok := byService[c.Service]; ok {
			return nil, output.Usage(fmt.Sprintf("sources %s and %s get the same service %s", other, s.ID, c.Service), "Use another id for "+s.ID+".")
		}
		byService[c.Service] = s.ID
		list = append(list, c)
	}
	return list, nil
}

// sourceKey returns the .env.local key of setting key for the source id, for
// example SOURCE_SALES_CMIS_PASSWORD.
func sourceKey(id, key string) string {
	return "SOURCE_" + strings.ToUpper(strings.ReplaceAll(id, "-", "_")) + "_" + key
}

// cmisSettings are the settings of the CMIS connector that upstream passes to
// plugin-batch-ingester, with their upstream defaults. The override of a
// setup of 'init --sources' gives each one to the CMIS ingester from the
// .env.local key of its source.
var cmisSettings = []struct{ Key, Default string }{
	{"CONNECTOR_ROOTS", ""},
	{"CMIS_URL", ""},
	{"CMIS_BINDING", "browser"},
	{"CMIS_REPOSITORY_ID", ""},
	{"CMIS_USERNAME", ""},
	{"CMIS_PASSWORD", ""},
	{"CMIS_ROOT_PATH", ""},
	{"CMIS_INCLUDE_PATHS", ""},
	{"CMIS_EXCLUDE_PATHS", ""},
	{"CMIS_INCLUDE_MIME_TYPES", ""},
	{"CMIS_EXCLUDE_MIME_TYPES", ""},
	{"CMIS_PAGE_SIZE", "100"},
	{"CMIS_ACL_FALLBACK", "fail-closed"},
}

// connectorSources reads the sources file path for init, checks each source,
// and sets c.ConnectorList. It returns the .env.local values of the sources:
// the CMIS settings under the keys of the source id, and the
// RAG_SECURITY_CMIS_* keys as they are, for the RAG service. password gives
// the CMIS password when the CMIS file has none.
func connectorSources(c *Config, path string, password func() (string, error)) (map[string]string, error) {
	f, err := ReadSourcesFile(path)
	if err != nil {
		return nil, err
	}
	if c.Alfresco >= 2 && c.SampleUI {
		return nil, output.Usage("--sources does not work with --alfresco 2 --sample-ui",
			"With two Alfresco instances, the sample UI does not find the documents of a connector source. Leave out --sample-ui or use one Alfresco.")
	}
	list, err := assignConnectors(f)
	if err != nil {
		return nil, err
	}
	values := map[string]string{}
	for i, s := range f.Sources {
		switch s.Type {
		case cmisType:
			cmis, url, err := readCMISFile(s.Env, fmt.Sprintf("source %s: env", s.ID), password)
			if err != nil {
				return nil, err
			}
			if _, ok := cmis["CMIS_SOURCE_ID"]; ok {
				return nil, output.Usage(fmt.Sprintf("source %s: env %s has CMIS_SOURCE_ID", s.ID, s.Env),
					"The source id is the id in the sources file. Remove CMIS_SOURCE_ID from that file.")
			}
			for k, v := range cmis {
				if strings.HasPrefix(k, "RAG_SECURITY_CMIS_") {
					values[k] = v
				} else {
					values[sourceKey(s.ID, k)] = v
				}
			}
			list[i].Source = url
		case filesystemType:
			// The path goes into the override in quotes.
			if strings.ContainsRune(s.Path, '\'') || strings.ContainsFunc(s.Path, unicode.IsControl) {
				return nil, output.Usage(fmt.Sprintf("source %s: invalid path %q", s.ID, s.Path), "Use a folder path with no single quote.")
			}
			if info, err := os.Stat(s.Path); err != nil || !info.IsDir() {
				return nil, output.Usage(fmt.Sprintf("source %s: %s is not a folder", s.ID, s.Path), "Create the folder first, or give the path of an existing one.")
			}
		}
	}
	c.ConnectorList = list
	return values, nil
}

// checkSourcesEnv returns a usage error when an existing .env.local, with the
// values merged, lacks the settings of the sources of c.
func checkSourcesEnv(c Config, merged map[string]string) error {
	for _, s := range c.ConnectorList {
		missing := merged[syncUserKey] == "" || merged[syncPasswordKey] == ""
		if s.Type == cmisType {
			missing = missing || merged[sourceKey(s.ID, "CMIS_URL")] == ""
		}
		if missing {
			return output.Usage(fmt.Sprintf("the existing %s has no settings for the source %s", EnvFile, s.ID), "Run init again without it, or in a new folder.")
		}
	}
	return nil
}

// renderConnectorList writes the services of the connector sources of a
// setup of 'init --sources' into the override, and returns the names of the
// volumes that they add. Each ingester gets its settings in its own
// environment block; the CMIS settings come from the .env.local keys of the
// source. The copies extend the upstream services, so they get every upstream
// setting, and differ in the connector, the port and the volumes.
func renderConnectorList(b *strings.Builder, list []Connector) []string {
	var volumes []string
	for _, c := range list {
		suffix := c.suffix()
		initService, jars, state := "connector-init", "connector-jars", "connector-state-data"
		if suffix != "" {
			initService, jars, state = "connector-init-"+suffix, "connector-jars-"+suffix, "connector-state-"+suffix
			volumes = append(volumes, jars, state)
		}
		fmt.Fprintf(b, "  %s:\n", initService)
		if suffix != "" {
			b.WriteString("    extends:\n      file: compose.content-lake.yaml\n      service: connector-init\n")
		}
		fmt.Fprintf(b, "    environment:\n      CONNECTOR_SOURCE_TYPE: %s\n", c.Type)
		if suffix != "" {
			fmt.Fprintf(b, "    volumes: !override\n      - \"${CONNECTOR_PLUGIN_PATH:-./connectors}:/user-connectors:ro\"\n      - %s:/out\n", jars)
		}
		fmt.Fprintf(b, "  %s:\n", c.Service)
		if suffix != "" {
			b.WriteString("    extends:\n      file: compose.content-lake.yaml\n      service: plugin-batch-ingester\n")
		}
		fmt.Fprintf(b, "    ports: !override\n      - \"${BIND_IP:-127.0.0.1}:%d:9096\"\n", c.Port)
		fmt.Fprintf(b, "    environment:\n      CONNECTOR_SOURCE_TYPE: %s\n", c.Type)
		var mounts []string
		switch c.Type {
		case filesystemType:
			readers := strings.Join(c.Readers, ",")
			if c.Everyone {
				readers = ""
			}
			fmt.Fprintf(b, "      CONNECTOR_ROOTS: \"\"\n      FILESYSTEM_SOURCE_ID: %s\n      FILESYSTEM_READ_PRINCIPALS: %s\n", quote(c.ID), quote(readers))
			// The long syntax: a Windows drive letter in the short one reads
			// as a separator.
			mounts = append(mounts, "      - type: bind\n        source: "+quote(c.Source)+"\n        target: /data/connector\n        read_only: true\n")
		case cmisType:
			fmt.Fprintf(b, "      CMIS_SOURCE_ID: %s\n", quote(c.ID))
			for _, s := range cmisSettings {
				fmt.Fprintf(b, "      %s: \"${%s:-%s}\"\n", s.Key, sourceKey(c.ID, s.Key), s.Default)
			}
		}
		if len(mounts) == 0 && suffix == "" {
			// The upstream ingester keeps its upstream volumes.
			continue
		}
		mounts = append(mounts, "      - "+jars+":/opt/content-lake/connectors:ro\n", "      - "+state+":/var/lib/content-lake/connector\n")
		if suffix == "" {
			mounts = append(mounts, "      - \"${SHAREPOINT_TOKEN_CACHE_HOST_PATH:-./sharepoint-auth}:/var/lib/content-lake/sharepoint-auth:ro\"\n")
		}
		b.WriteString("    volumes: !override\n" + strings.Join(mounts, ""))
		if suffix != "" {
			fmt.Fprintf(b, "    depends_on: !override\n      hxpr-app:\n        condition: service_healthy\n      %s:\n        condition: service_completed_successfully\n", initService)
		}
	}
	return volumes
}
