package setup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/AlfrescoLabs/openarch-app/internal/output"
	"github.com/AlfrescoLabs/openarch-app/internal/stack"
)

// TestUpgrade080Unchanged proves that a setup made by 0.8.0 keeps its
// services, ports, volumes and source ids: the testdata holds the
// openarch-app.yaml, compose.override.yaml and compose arguments, endpoints and
// sync targets that 0.8.0 wrote for each kind of connector setup.
func TestUpgrade080Unchanged(t *testing.T) {
	dirs, err := filepath.Glob(filepath.Join("testdata", "upgrade-0.8.0", "*"))
	if err != nil || len(dirs) != 3 {
		t.Fatalf("testdata: %v, %v", dirs, err)
	}
	for _, dir := range dirs {
		name := filepath.Base(dir)
		c, err := Load(dir)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(c.ConnectorList) != 0 {
			t.Errorf("%s: a 0.8.0 file has connectors %+v", name, c.ConnectorList)
		}
		if got, want := string(renderOverride(c)), string(mustRead(t, filepath.Join(dir, OverrideFile))); got != want {
			t.Errorf("%s: override changed:\n%s\nwant:\n%s", name, got, want)
		}
		var b strings.Builder
		// The arguments hold paths of this system.
		b.WriteString(filepath.ToSlash(strings.Join(ComposeArgs(c), " ")) + "\n")
		for _, e := range (Setup{Dir: "/x", Config: c}).Endpoints() {
			b.WriteString(e.Name + " " + e.URL + "\n")
		}
		for _, x := range syncTargets(c) {
			fmt.Fprintf(&b, "%s %s %d\n", x.source, x.service, x.port)
		}
		if got, want := b.String(), string(mustRead(t, filepath.Join(dir, "lifecycle.txt"))); got != want {
			t.Errorf("%s: lifecycle changed:\n%s\nwant:\n%s", name, got, want)
		}
		// Saving the setup again writes the same file: no connectors field.
		out := t.TempDir()
		if err := Save(out, c); err != nil {
			t.Fatal(err)
		}
		if got, want := string(mustRead(t, filepath.Join(out, ConfigFile))), string(mustRead(t, filepath.Join(dir, ConfigFile))); got != want {
			t.Errorf("%s: saved config changed:\n%s\nwant:\n%s", name, got, want)
		}
		// The override of a 0.8.0 setup sets no source id, so the folder keeps
		// FILESYSTEM_SOURCE_ID=filesystem and CMIS its CMIS_SOURCE_ID or the
		// repository id.
		if o := string(renderOverride(c)); strings.Contains(o, "SOURCE_ID") {
			t.Errorf("%s: the override sets a source id", name)
		}
	}

	// The list of a 0.8.0 setup with both sources.
	c, err := Load(filepath.Join("testdata", "upgrade-0.8.0", "cmis-filesystem"))
	if err != nil {
		t.Fatal(err)
	}
	got := fmt.Sprintf("%+v", c.ConnectorSources())
	want := "[{Type:cmis ID:cmis Source:" + c.CMIS + " Port:9096 Service:plugin-batch-ingester Readers:[] Everyone:false} " +
		"{Type:filesystem ID:filesystem Source:/tmp/shares/contracts Port:9097 Service:plugin-batch-ingester-filesystem Readers:[] Everyone:false}]"
	if got != want {
		t.Errorf("list = %s\nwant %s", got, want)
	}
	if c.Connectors() != 2 || c.Connector() != "cmis" {
		t.Errorf("connectors = %d, %q", c.Connectors(), c.Connector())
	}
}

// writeSources writes a sources file and the files it names into a new
// folder, and returns its path and the two folders.
func writeSources(t *testing.T, body string) (string, string, string) {
	t.Helper()
	dir := t.TempDir()
	for _, d := range []string{"contracts", "hr"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "cmis-sales.env"), []byte("CMIS_URL="+cmisURL+"\nCMIS_USERNAME=reader\nCMIS_ROOT_PATH=/Sites/sales\nRAG_SECURITY_CMIS_ENABLED=true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "sources.yaml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path, filepath.Join(dir, "contracts"), filepath.Join(dir, "hr")
}

const threeSources = `sources:
  - type: cmis
    id: sales
    env: cmis-sales.env
  - type: filesystem
    id: contracts
    path: contracts
    readers: [jim, dwight]
  - type: filesystem
    id: hr
    path: ./hr
    everyone: true
`

func TestReadSourcesFile(t *testing.T) {
	path, contracts, _ := writeSources(t, threeSources)
	f, err := ReadSourcesFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Sources) != 3 || f.Sources[1].Path != contracts || f.Sources[0].Env != filepath.Join(filepath.Dir(path), "cmis-sales.env") {
		t.Errorf("sources = %+v", f.Sources)
	}
	home, _ := os.UserHomeDir()
	if p, err := sourcePath("/base", "~/docs"); err != nil || p != filepath.Join(home, "docs") {
		t.Errorf("~ path = %q, %v", p, err)
	}

	fs := func(id string) string {
		return "  - type: filesystem\n    id: " + id + "\n    path: contracts\n    everyone: true\n"
	}
	nine := "sources:\n"
	for i := range 9 {
		nine += fs(fmt.Sprintf("f%d", i))
	}
	for _, c := range []struct{ body, want string }{
		{"sources: []\n", "has no sources"},
		{"other: 1\n", "cannot read --sources"},
		{nine, "has 9 sources, at most 8 work"},
		{"sources:\n" + fs("Sales"), `invalid source id "Sales"`},
		{"sources:\n" + fs("a_b"), `invalid source id "a_b"`},
		{"sources:\n" + fs(strings.Repeat("a", 41)), "invalid source id"},
		{"sources:\n" + fs("data"), "the source id data is reserved"},
		{"sources:\n" + fs("a") + fs("a"), "the source id a is used twice"},
		{"sources:\n  - type: cmis\n    id: a\n    env: x.env\n  - type: cmis\n    id: b\n    env: y.env\n", "sources a and b are both CMIS, at most one works"},
		{"sources:\n  - type: cmis\n    id: a\n", "source a needs env"},
		{"sources:\n  - type: cmis\n    id: a\n    env: x.env\n    readers: [jim]\n", "path, readers and everyone are for a filesystem source"},
		{"sources:\n  - type: filesystem\n    id: a\n    everyone: true\n", "source a needs path"},
		{"sources:\n  - type: filesystem\n    id: a\n    path: contracts\n", "source a needs readers or everyone: true"},
		{"sources:\n  - type: filesystem\n    id: a\n    path: contracts\n    readers: [jim]\n    everyone: true\n", "cannot be combined"},
		{"sources:\n  - type: filesystem\n    id: a\n    path: contracts\n    readers: [GROUP_Sales]\n", "reader GROUP_Sales is a group"},
		{"sources:\n  - type: filesystem\n    id: a\n    path: contracts\n    readers: [\"jim halpert\"]\n", `invalid reader "jim halpert"`},
		{"sources:\n  - type: filesystem\n    id: a\n    path: contracts\n    env: x.env\n    everyone: true\n", "env is for a CMIS source"},
		{"sources:\n  - type: sharepoint\n    id: a\n", `source a has type "sharepoint"`},
	} {
		p, _, _ := writeSources(t, c.body)
		_, err := ReadSourcesFile(p)
		if output.CodeOf(err) != output.ExitUsage || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: %v, want %q", c.body, err, c.want)
		}
	}
	if _, err := ReadSourcesFile(filepath.Join(t.TempDir(), "none.yaml")); output.CodeOf(err) != output.ExitUsage || !strings.Contains(err.Error(), "does not exist") {
		t.Errorf("missing file: %v", err)
	}
}

func TestAssignConnectors(t *testing.T) {
	spec := func(list ...string) SourcesFile {
		var f SourcesFile
		for _, s := range list {
			typ, id, _ := strings.Cut(s, ":")
			f.Sources = append(f.Sources, SourceSpec{Type: typ, ID: id})
		}
		return f
	}
	for _, c := range []struct {
		f    SourcesFile
		want string
	}{
		// CMIS and a folder: the services and ports of a 0.8.0 setup.
		{spec("cmis:sales", "filesystem:contracts", "filesystem:hr"),
			"plugin-batch-ingester:9096 plugin-batch-ingester-filesystem:9097 plugin-batch-ingester-hr:9098"},
		{spec("filesystem:contracts", "filesystem:hr", "cmis:sales"),
			"plugin-batch-ingester:9096 plugin-batch-ingester-hr:9097 plugin-batch-ingester-sales:9098"},
		{spec("filesystem:contracts"), "plugin-batch-ingester:9096"},
	} {
		list, err := assignConnectors(c.f)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, x := range list {
			got = append(got, fmt.Sprintf("%s:%d", x.Service, x.Port))
		}
		if strings.Join(got, " ") != c.want {
			t.Errorf("%v: %s, want %s", c.f, strings.Join(got, " "), c.want)
		}
	}
	// An id that gives the name of another service.
	if _, err := assignConnectors(spec("cmis:sales", "filesystem:contracts", "filesystem:filesystem")); output.CodeOf(err) != output.ExitUsage ||
		!strings.Contains(err.Error(), "sources contracts and filesystem get the same service plugin-batch-ingester-filesystem") {
		t.Errorf("same service: %v", err)
	}
}

func TestInitSources(t *testing.T) {
	path, contracts, hr := writeSources(t, threeSources)
	dir := filepath.Join(t.TempDir(), "setup")
	opts := initOpts(dir)
	opts.SourcesFile = path
	opts.CMISPassword = func() (string, error) { return "pa$s#1", nil }
	res, err := Init(context.Background(), (&fakeSystem{}).env(), opts)
	if err != nil {
		t.Fatal(err)
	}
	c, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if c.Filesystem != "" || c.CMIS != "" || c.Connector() != "" || c.Connectors() != 3 {
		t.Errorf("config = %+v", c)
	}
	want := []Connector{
		{Type: "cmis", ID: "sales", Source: cmisURL, Port: 9096, Service: "plugin-batch-ingester"},
		{Type: "filesystem", ID: "contracts", Source: contracts, Port: 9097, Service: "plugin-batch-ingester-filesystem", Readers: []string{"jim", "dwight"}},
		{Type: "filesystem", ID: "hr", Source: hr, Port: 9098, Service: "plugin-batch-ingester-hr", Everyone: true},
	}
	if fmt.Sprint(c.ConnectorList) != fmt.Sprint(want) {
		t.Errorf("connectors = %+v\nwant %+v", c.ConnectorList, want)
	}
	raw := string(mustRead(t, filepath.Join(dir, EnvFile)))
	if !strings.Contains(raw, "\nSOURCE_SALES_CMIS_PASSWORD='pa$s#1'\n") || !strings.Contains(raw, "\nSOURCE_SALES_CMIS_URL='"+cmisURL+"'\n") {
		t.Errorf(".env.local:\n%s", raw)
	}
	local := ParseEnv([]byte(raw))
	for k, want := range map[string]string{"SOURCE_SALES_CMIS_ROOT_PATH": "/Sites/sales", "RAG_SECURITY_CMIS_ENABLED": "true", syncUserKey: syncUser} {
		if local[k] != want {
			t.Errorf("%s = %q, want %q", k, local[k], want)
		}
	}
	// The settings of each ingester are in the override, not global keys.
	for _, k := range []string{"CONNECTOR_SOURCE_TYPE", "CONNECTOR_PORT", "CMIS_URL", "CMIS_PASSWORD", "CONNECTOR_HOST_PATH", readersKey} {
		if _, ok := local[k]; ok {
			t.Errorf(".env.local has the global key %s", k)
		}
	}
	if got := strings.Join(ComposeArgs(c), " "); !strings.HasSuffix(got, "--profile alfresco --profile connector") {
		t.Errorf("compose args: %s", got)
	}
	if last := res.Next[len(res.Next)-1]; !strings.Contains(last, "reads the 3 connector sources") {
		t.Errorf("next = %v", res.Next)
	}
	var b strings.Builder
	if err := res.WriteText(&b); err != nil || !strings.Contains(b.String(), "(1 Alfresco, the connector sources sales, contracts, hr)") {
		t.Errorf("text = %q, %v", b.String(), err)
	}
	if string(mustRead(t, filepath.Join(dir, OverrideFile))) != string(renderOverride(c)) {
		t.Error("init and up write different overrides")
	}

	// Usage errors.
	for _, x := range []struct {
		change func(*InitOptions)
		want   string
	}{
		{func(o *InitOptions) { o.Settings.Filesystem = contracts; o.FilesystemEveryone = true }, "--sources cannot be combined with --cmis-env or --filesystem"},
		{func(o *InitOptions) { o.CMISEnv = "cmis.env" }, "--sources cannot be combined"},
		{func(o *InitOptions) { o.Settings.Sources = stack.Sources{Alfresco: 2}; o.Settings.SampleUI = true }, "--sources does not work with --alfresco 2 --sample-ui"},
		{func(o *InitOptions) { o.CMISPassword = nil }, "the CMIS password is missing"},
	} {
		o := initOpts(filepath.Join(t.TempDir(), "setup"))
		o.SourcesFile = path
		o.CMISPassword = opts.CMISPassword
		x.change(&o)
		if _, err := Init(context.Background(), (&fakeSystem{}).env(), o); output.CodeOf(err) != output.ExitUsage || !strings.Contains(err.Error(), x.want) {
			t.Errorf("%v, want %q", err, x.want)
		}
	}
	// The CMIS file cannot set the source id.
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "cmis-sales.env"), []byte("CMIS_URL="+cmisURL+"\nCMIS_USERNAME=r\nCMIS_PASSWORD=p\nCMIS_SOURCE_ID=x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	o := initOpts(filepath.Join(t.TempDir(), "setup"))
	o.SourcesFile = path
	if _, err := Init(context.Background(), (&fakeSystem{}).env(), o); output.CodeOf(err) != output.ExitUsage || !strings.Contains(err.Error(), "has CMIS_SOURCE_ID") {
		t.Errorf("CMIS_SOURCE_ID: %v", err)
	}
	// A kept .env.local without the settings of the sources is refused.
	p2, _, _ := writeSources(t, "sources:\n  - type: filesystem\n    id: hr\n    path: hr\n    everyone: true\n")
	dir2 := filepath.Join(t.TempDir(), "setup")
	if err := os.MkdirAll(dir2, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir2, EnvFile), []byte("HXPR_PASSWORD=p\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	o = initOpts(dir2)
	o.SourcesFile = p2
	if _, err := Init(context.Background(), (&fakeSystem{}).env(), o); output.CodeOf(err) != output.ExitUsage || !strings.Contains(err.Error(), "no settings for the source hr") {
		t.Errorf("kept .env.local: %v", err)
	}
}

func sourcesConfig() Config {
	return Config{Sources: srcOf("alfresco"), Context: "app", BindIP: "127.0.0.1", ConnectorList: []Connector{
		{Type: "cmis", ID: "sales", Source: cmisURL, Port: 9096, Service: "plugin-batch-ingester"},
		{Type: "filesystem", ID: "contracts", Source: "/data/contracts", Port: 9097, Service: "plugin-batch-ingester-filesystem", Readers: []string{"jim", "dwight"}},
		{Type: "filesystem", ID: "hr", Source: `C:\Users\toby\hr $1`, Port: 9098, Service: "plugin-batch-ingester-hr", Everyone: true},
		{Type: "cmis", ID: "big-docs", Source: cmisURL, Port: 9099, Service: "plugin-batch-ingester-big-docs"},
	}}
}

func TestOverrideSources(t *testing.T) {
	o := string(renderOverride(sourcesConfig()))
	for _, want := range []string{
		// The upstream ingester runs the first source, CMIS here.
		"  connector-init:\n    environment:\n      CONNECTOR_SOURCE_TYPE: cmis\n  plugin-batch-ingester:\n    ports: !override\n      - \"${BIND_IP:-127.0.0.1}:9096:9096\"\n" +
			"    environment:\n      CONNECTOR_SOURCE_TYPE: cmis\n      CMIS_SOURCE_ID: \"sales\"\n      CONNECTOR_ROOTS: \"${SOURCE_SALES_CONNECTOR_ROOTS:-}\"\n      CMIS_URL: \"${SOURCE_SALES_CMIS_URL:-}\"\n",
		"      CMIS_PASSWORD: \"${SOURCE_SALES_CMIS_PASSWORD:-}\"\n",
		"      CMIS_ACL_FALLBACK: \"${SOURCE_SALES_CMIS_ACL_FALLBACK:-fail-closed}\"\n  connector-init-filesystem:\n",
		// The first folder keeps the names of a 0.8.0 setup.
		"  plugin-batch-ingester-filesystem:\n    extends:\n      file: compose.content-lake.yaml\n      service: plugin-batch-ingester\n    ports: !override\n      - \"${BIND_IP:-127.0.0.1}:9097:9096\"\n" +
			"    environment:\n      CONNECTOR_SOURCE_TYPE: filesystem\n      CONNECTOR_ROOTS: \"\"\n      FILESYSTEM_SOURCE_ID: \"contracts\"\n      FILESYSTEM_READ_PRINCIPALS: \"jim,dwight\"\n" +
			"    volumes: !override\n      - type: bind\n        source: \"/data/contracts\"\n        target: /data/connector\n        read_only: true\n" +
			"      - connector-jars-filesystem:/opt/content-lake/connectors:ro\n      - connector-state-filesystem:/var/lib/content-lake/connector\n" +
			"    depends_on: !override\n      hxpr-app:\n        condition: service_healthy\n      connector-init-filesystem:\n        condition: service_completed_successfully\n",
		// Everyone, and a Windows path with a $ that Compose must keep.
		"      FILESYSTEM_SOURCE_ID: \"hr\"\n      FILESYSTEM_READ_PRINCIPALS: \"\"\n",
		"        source: \"C:\\\\Users\\\\toby\\\\hr $$1\"\n",
		"  connector-init-hr:\n    extends:\n      file: compose.content-lake.yaml\n      service: connector-init\n    environment:\n      CONNECTOR_SOURCE_TYPE: filesystem\n" +
			"    volumes: !override\n      - \"${CONNECTOR_PLUGIN_PATH:-./connectors}:/user-connectors:ro\"\n      - connector-jars-hr:/out\n",
		// A CMIS source in a copy has no folder mount.
		"      CMIS_URL: \"${SOURCE_BIG_DOCS_CMIS_URL:-}\"\n",
		"    volumes: !override\n      - connector-jars-big-docs:/opt/content-lake/connectors:ro\n      - connector-state-big-docs:/var/lib/content-lake/connector\n    depends_on: !override\n",
		"volumes:\n  hxpr-data:\n  connector-jars-filesystem:\n  connector-state-filesystem:\n  connector-jars-hr:\n  connector-state-hr:\n  connector-jars-big-docs:\n  connector-state-big-docs:\n",
	} {
		if !strings.Contains(o, want) {
			t.Errorf("override has no %q:\n%s", want, o)
		}
	}
	// The upstream ingester keeps its volumes for CMIS, and the legacy keys
	// are not used.
	if strings.Contains(o, "connector-state-data") || strings.Contains(o, "CONNECTOR_HOST_PATH") {
		t.Errorf("override:\n%s", o)
	}

	// The file is YAML with one entry for each service.
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(o), &doc); err != nil {
		t.Fatalf("override is not YAML: %v", err)
	}
	var services []string
	root := doc.Content[0]
	for i := 0; i < len(root.Content); i += 2 {
		if root.Content[i].Value == "services" {
			for j := 0; j < len(root.Content[i+1].Content); j += 2 {
				services = append(services, root.Content[i+1].Content[j].Value)
			}
		}
	}
	if got := strings.Join(services, " "); got != "hxpr-app hxpr-data-init rag-service connector-init plugin-batch-ingester connector-init-filesystem plugin-batch-ingester-filesystem "+
		"connector-init-hr plugin-batch-ingester-hr connector-init-big-docs plugin-batch-ingester-big-docs" {
		t.Errorf("services = %s", got)
	}

	// A folder first: the upstream ingester mounts it, with its upstream
	// volumes.
	c := Config{Sources: srcOf("alfresco"), ConnectorList: []Connector{{Type: "filesystem", ID: "docs", Source: "/d", Port: 9096, Service: "plugin-batch-ingester", Everyone: true}}}
	o = string(renderOverride(c))
	if !strings.Contains(o, "        read_only: true\n      - connector-jars:/opt/content-lake/connectors:ro\n      - connector-state-data:/var/lib/content-lake/connector\n"+
		"      - \"${SHAREPOINT_TOKEN_CACHE_HOST_PATH:-./sharepoint-auth}:/var/lib/content-lake/sharepoint-auth:ro\"\nvolumes:\n  hxpr-data:\n") {
		t.Errorf("one folder:\n%s", o)
	}
}

func TestSyncSources(t *testing.T) {
	s := newSetup(t, sourcesConfig())
	f, err := os.OpenFile(filepath.Join(s.Dir, EnvFile), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("CONNECTOR_SYNC_USERNAME=sync\nCONNECTOR_SYNC_PASSWORD=secret\n"); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	opts := SyncOptions{Timeout: 60, Interval: time.Millisecond}
	api := &fakeSyncAPI{statuses: []string{"COMPLETED", "COMPLETED", "COMPLETED", "COMPLETED"}}
	all, err := Sync(context.Background(), Env{HTTP: &http.Client{Transport: api}}, s, opts)
	if err != nil || len(all) != 4 || !all.OK() {
		t.Fatalf("results = %+v, %v", all, err)
	}
	var posts []string
	for _, r := range api.requests {
		if strings.HasPrefix(r, "POST") {
			posts = append(posts, strings.Fields(r)[1])
		}
	}
	if got := strings.Join(posts, " "); got != "http://127.0.0.1:9096/api/sync/configured http://127.0.0.1:9097/api/sync/configured http://127.0.0.1:9098/api/sync/configured http://127.0.0.1:9099/api/sync/configured" {
		t.Errorf("posts = %s", got)
	}
	if j, err := json.Marshal(all); err != nil || !strings.HasPrefix(string(j), `[{"id":"sales","source":"`+cmisURL+`"`) {
		t.Errorf("json = %s, %v", j, err)
	}

	// One source: a JSON object, as before.
	opts.Source = "hr"
	api = &fakeSyncAPI{statuses: []string{"COMPLETED"}}
	one, err := Sync(context.Background(), Env{HTTP: &http.Client{Transport: api}}, s, opts)
	if err != nil || len(one) != 1 || !strings.HasPrefix(api.requests[0], "POST http://127.0.0.1:9098/") {
		t.Fatalf("one = %+v, %v, %v", one, err, api.requests)
	}
	if j, _ := json.Marshal(one); !strings.HasPrefix(string(j), `{"id":"hr","source":"C:\\Users\\toby\\hr $1"`) {
		t.Errorf("json = %s", j)
	}
	var b strings.Builder
	if err := one.WriteText(&b); err != nil || !strings.HasPrefix(b.String(), `Synced hr (C:\Users\toby\hr $1): 3 found`) {
		t.Errorf("text = %q", b.String())
	}
	opts.Source = "nope"
	_, err = Sync(context.Background(), Env{}, s, opts)
	var oe *output.Error
	if !errors.As(err, &oe) || oe.Code != output.ExitUsage || oe.Message != "the setup has no source nope" || oe.Hint != "Its sources: sales, contracts, hr, big-docs." {
		t.Errorf("unknown source: %v", err)
	}

	// A 0.8.0 setup names its sources cmis and filesystem.
	legacy := newSetup(t, Config{Sources: srcOf("alfresco"), Context: "app", Filesystem: "/data", CMIS: "http://cmis"})
	if err := os.WriteFile(filepath.Join(legacy.Dir, EnvFile), []byte("CONNECTOR_SYNC_USERNAME=sync\nCONNECTOR_SYNC_PASSWORD=secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	api = &fakeSyncAPI{statuses: []string{"COMPLETED"}}
	one, err = Sync(context.Background(), Env{HTTP: &http.Client{Transport: api}}, legacy, SyncOptions{Source: "filesystem", Timeout: 60, Interval: time.Millisecond})
	if err != nil || len(one) != 1 || one[0].Source != "/data" || one[0].ID != "" || !strings.HasPrefix(api.requests[0], "POST http://127.0.0.1:9097/") {
		t.Errorf("legacy one = %+v, %v", one, err)
	}

	var urls []string
	for _, e := range s.Endpoints() {
		urls = append(urls, e.Name+" "+e.URL)
	}
	if got := strings.Join(urls, "\n"); !strings.Contains(got, "Sync API of the filesystem source hr (openarch app sync --source hr) http://127.0.0.1:9098/api/sync/") ||
		!strings.Contains(got, "Sync API of the cmis source sales (openarch app sync --source sales) http://127.0.0.1:9096/api/sync/") {
		t.Errorf("endpoints:\n%s", got)
	}
}
