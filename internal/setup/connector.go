package setup

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/AlfrescoLabs/openarch-app/internal/output"
	"github.com/AlfrescoLabs/openarch-app/internal/stack"
)

// The sync account in .env.local. It guards the sync API of
// plugin-batch-ingester; upstream has no default for it.
const (
	syncUserKey     = "CONNECTOR_SYNC_USERNAME"
	syncPasswordKey = "CONNECTOR_SYNC_PASSWORD"
	syncUser        = "sync"
)

// checkConnector returns a usage error when the connector sources of c, with
// a CMIS source when cmis is set, do not fit with the other sources. With two
// Alfresco instances, the sample UI sends one login for each Alfresco source
// and none for a connector source, so the RAG service finds none of its
// documents.
func checkConnector(c Config, cmis bool) error {
	cmis = cmis || c.CMIS != ""
	if !cmis && c.Filesystem == "" {
		return nil
	}
	flag, name := "--filesystem", "filesystem"
	if cmis {
		flag, name = "--cmis-env", "CMIS"
	}
	if c.Alfresco >= 2 && c.SampleUI {
		return output.Usage(flag+" does not work with --alfresco 2 --sample-ui",
			"With two Alfresco instances, the sample UI does not find the documents of a "+name+" source. Leave out --sample-ui or use one Alfresco.")
	}
	return nil
}

// connectorValues returns the .env.local values that every connector source
// of c needs. The sync API binds to the bind IP. A setup of 'init --sources'
// has the source type and the port of each ingester in the override, so it
// gets only the sync account here.
func connectorValues(c Config) (map[string]string, error) {
	// Upstream has no sync account to keep, so it is random also with
	// --default-secrets.
	password, err := NewPassword()
	if err != nil {
		return nil, err
	}
	v := map[string]string{
		syncUserKey:     syncUser,
		syncPasswordKey: password,
	}
	if c.Connector() != "" {
		v["CONNECTOR_SOURCE_TYPE"] = c.Connector()
		v["CONNECTOR_PORT"] = fmt.Sprintf("%s:%d", c.BindIP, stack.ConnectorPort)
	}
	return v, nil
}

// SyncOptions select how Sync waits for the sync job.
type SyncOptions struct {
	// Source is the id of the one source to sync. Empty syncs them all.
	Source string
	// Timeout is the wait limit in seconds.
	Timeout int
	// Interval is the time between two status calls. Zero means 2 seconds.
	Interval time.Duration
}

// SyncResult is the outcome of Sync: the counts of the sync job.
type SyncResult struct {
	// ID is the source id, for a setup of 'init --sources' only.
	ID string `json:"id,omitempty"`
	// Source is the folder of the filesystem source, or the URL of the CMIS
	// source.
	Source     string `json:"source"`
	JobID      string `json:"jobId"`
	Status     string `json:"status"`
	Discovered int    `json:"discovered"`
	Synced     int    `json:"synced"`
	Skipped    int    `json:"skipped"`
	Failed     int    `json:"failed"`
	Deleted    int    `json:"deleted"`
	OK         bool   `json:"ok"`
}

// WriteText writes the human-readable form.
func (r SyncResult) WriteText(w io.Writer) error {
	verdict := "Synced"
	if !r.OK {
		verdict = "Sync FAILED for"
	}
	what := r.Source
	if r.ID != "" {
		what = r.ID + " (" + r.Source + ")"
	}
	_, err := fmt.Fprintf(w, "%s %s: %d found, %d synced, %d skipped, %d failed, %d deleted (job %s, %s).\n",
		verdict, what, r.Discovered, r.Synced, r.Skipped, r.Failed, r.Deleted, r.JobID, r.Status)
	return err
}

// syncJob is a job of the plugin-batch-ingester sync API.
type syncJob struct {
	JobID      string `json:"jobId"`
	Status     string `json:"status"`
	Discovered int    `json:"discoveredCount"`
	Synced     int    `json:"syncedCount"`
	Skipped    int    `json:"skippedCount"`
	Failed     int    `json:"failedCount"`
	Deleted    int    `json:"deletedCount"`
}

// SyncResults are the outcomes of Sync, one for each connector source, in
// the order of ConnectorSources. JSON output keeps the object of a single
// source as it is, and is an array with more sources.
type SyncResults []SyncResult

// OK reports whether every sync ended well.
func (r SyncResults) OK() bool {
	for _, x := range r {
		if !x.OK {
			return false
		}
	}
	return len(r) > 0
}

// WriteText writes one line for each source.
func (r SyncResults) WriteText(w io.Writer) error {
	for _, x := range r {
		if err := x.WriteText(w); err != nil {
			return err
		}
	}
	return nil
}

// MarshalJSON writes a single result as an object, as before a setup could
// have two connector sources.
func (r SyncResults) MarshalJSON() ([]byte, error) {
	if len(r) == 1 {
		return json.Marshal(r[0])
	}
	return json.Marshal([]SyncResult(r))
}

// syncTarget is the ingester of one connector source. id is set for a setup
// of 'init --sources' only.
type syncTarget struct {
	id, source, service string
	port                int
}

// syncTargets returns the ingesters of the connector sources of c.
func syncTargets(c Config) []syncTarget {
	var t []syncTarget
	for _, s := range c.ConnectorSources() {
		x := syncTarget{source: s.Source, service: s.Service, port: s.Port}
		if len(c.ConnectorList) > 0 {
			x.id = s.ID
		}
		t = append(t, x)
	}
	return t
}

// Sync syncs each connector source in turn and waits until its job ends. The
// ingesters have no schedule: a sync runs only when their API is called, with
// the sync account of .env.local. A failed job does not stop the next source.
func Sync(ctx context.Context, env Env, s Setup, opts SyncOptions) (SyncResults, error) {
	targets := syncTargets(s.Config)
	if len(targets) == 0 {
		return nil, output.Usage("the setup has no filesystem or CMIS source",
			"Create a setup with one: openarch app init --filesystem <folder> --filesystem-reader <user>, or --cmis-env <file>.")
	}
	if opts.Source != "" {
		list := s.Config.ConnectorSources()
		i := slices.IndexFunc(list, func(c Connector) bool { return c.ID == opts.Source })
		if i < 0 {
			ids := make([]string, len(list))
			for j, c := range list {
				ids[j] = c.ID
			}
			return nil, output.Usage("the setup has no source "+opts.Source, "Its sources: "+strings.Join(ids, ", ")+".")
		}
		targets = targets[i : i+1]
	}
	values, err := s.env()
	if err != nil {
		return nil, err
	}
	user, password := values[syncUserKey], values[syncPasswordKey]
	if user == "" || password == "" {
		return nil, output.Usage(fmt.Sprintf("%s has no %s or %s", EnvFile, syncUserKey, syncPasswordKey), "")
	}
	interval := opts.Interval
	if interval == 0 {
		interval = 2 * time.Second
	}
	var results SyncResults
	for _, t := range targets {
		res, err := syncOne(ctx, env, contextHost(s.Config.BindIP), t, user, password, interval, opts.Timeout)
		if err != nil {
			return results, err
		}
		results = append(results, res)
	}
	return results, nil
}

// syncOne starts a sync on the ingester of t and waits until it ends.
func syncOne(ctx context.Context, env Env, host string, t syncTarget, user, password string, interval time.Duration, timeout int) (SyncResult, error) {
	res := SyncResult{ID: t.id, Source: t.source}
	api := fmt.Sprintf("http://%s:%d/api/sync", host, t.port)
	job, err := syncCall(ctx, env, t.service, http.MethodPost, api+"/configured", user, password)
	deadline := time.Now().Add(time.Duration(timeout) * time.Second)
	for err == nil && job.Status == "RUNNING" {
		if time.Now().After(deadline) {
			return res, output.NewError(output.ExitUnhealthy, fmt.Sprintf("the sync job %s still runs after %d s", job.JobID, timeout),
				"It goes on in the background. Run 'openarch app sync' again later, or see 'openarch app logs "+t.service+"'.")
		}
		select {
		case <-ctx.Done():
			return res, ctx.Err()
		case <-time.After(interval):
		}
		job, err = syncCall(ctx, env, t.service, http.MethodGet, api+"/status/"+url.PathEscape(job.JobID), user, password)
	}
	if err != nil {
		return res, err
	}
	res.JobID, res.Status = job.JobID, job.Status
	res.Discovered, res.Synced, res.Skipped, res.Failed, res.Deleted = job.Discovered, job.Synced, job.Skipped, job.Failed, job.Deleted
	res.OK = job.Status == "COMPLETED" && job.Failed == 0
	return res, nil
}

// syncCall calls the sync API of service and returns its job.
func syncCall(ctx context.Context, env Env, service, method, u, user, password string) (syncJob, error) {
	var job syncJob
	req, err := http.NewRequestWithContext(ctx, method, u, nil)
	if err != nil {
		return job, err
	}
	req.SetBasicAuth(user, password)
	resp, err := env.HTTP.Do(req)
	if err != nil {
		return job, output.NewError(output.ExitUnhealthy, fmt.Sprintf("the sync API of %s does not answer: %v", service, err),
			"Start the stack with 'openarch app up', then check 'openarch app status'.")
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return job, output.NewError(output.ExitAuth, "the sync API refused the account in "+EnvFile,
			fmt.Sprintf("Check %s and %s in %s, then run 'openarch app up' so that the container gets them.", syncUserKey, syncPasswordKey, EnvFile))
	case resp.StatusCode != http.StatusOK:
		return job, output.NewError(output.ExitRemote, fmt.Sprintf("the sync API answered %s to %s %s", resp.Status, method, req.URL.Path), "See 'openarch app logs "+service+"'.")
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&job); err != nil || job.JobID == "" {
		return job, output.NewError(output.ExitRemote, "the sync API sent no job for "+req.URL.Path, "See 'openarch app logs "+service+"'.")
	}
	return job, nil
}
