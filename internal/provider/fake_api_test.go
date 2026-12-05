package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeKiri is an in-memory Kiri Cloud API with the behaviour the provider relies on: waiting clusters and join codes,
// cluster templates that add labels, notes kept trimmed, roles whose id comes from the name, live bindings only, and
// project shares listed in cluster order.
type fakeKiri struct {
	t   *testing.T
	srv *httptest.Server
	mu  sync.Mutex

	nextID   int64
	clusters map[int64]*apiCluster
	roles    map[string]*apiRole
	bindings map[int64]*apiBinding
	projects map[int64]*apiProject
	codes    int
	// managed counts writes that carried Kiri-Managed-By: terraform, by path prefix.
	managed map[string]int
	// reads counts GETs of each cluster (for wait_for_connection).
	reads map[int64]int
	// connectAfter connects a cluster on its nth read, when set.
	connectAfter map[int64]int
}

func newFakeKiri(t *testing.T) *fakeKiri {
	f := &fakeKiri{t: t, nextID: 100, clusters: map[int64]*apiCluster{}, roles: map[string]*apiRole{}, bindings: map[int64]*apiBinding{},
		projects: map[int64]*apiProject{}, managed: map[string]int{}, reads: map[int64]int{}, connectAfter: map[int64]int{}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

var (
	reCluster     = regexp.MustCompile(`^/v1/orgs/7/deck/clusters/(\d+)$`)
	reJoinCode    = regexp.MustCompile(`^/v1/orgs/7/deck/clusters/(\d+)/agent/join-code$`)
	reRole        = regexp.MustCompile(`^/v1/orgs/7/deck/access/roles/([a-z0-9-]+)$`)
	reBinding     = regexp.MustCompile(`^/v1/orgs/7/deck/access/bindings/(\d+)$`)
	reProject     = regexp.MustCompile(`^/v1/orgs/7/deck/projects/(\d+)$`)
	nonSlugChars  = regexp.MustCompile(`[^a-z0-9]+`)
	fakeBuiltins  = []string{"viewer", "operator", "admin"}
	fakeTimestamp = "2026-12-05T10:00:00Z"
)

func (f *fakeKiri) id() int64 { f.nextID++; return f.nextID }

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func refuse(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func (f *fakeKiri) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer ks_test" {
		refuse(w, 401, "not signed in")
		return
	}
	if r.Header.Get("Kiri-Managed-By") == "terraform" {
		f.managed[strings.SplitN(strings.TrimPrefix(r.URL.Path, "/v1/orgs/7/deck/"), "/", 2)[0]]++
	}
	var body map[string]json.RawMessage
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	get := func(k string, dst any) bool {
		raw, ok := body[k]
		if !ok || string(raw) == "null" {
			return false
		}
		_ = json.Unmarshal(raw, dst)
		return true
	}
	p := r.URL.Path
	managed := r.Header.Get("Kiri-Managed-By")
	switch {
	case p == "/v1/orgs" && r.Method == "GET":
		writeJSON(w, 200, map[string]any{"items": []map[string]any{{"id": 7, "slug": "acme", "name": "Acme", "role": "owner", "current": true}}, "current": 7})
	case p == "/v1/orgs/7/deck/agent/connect":
		writeJSON(w, 200, map[string]any{"chart": "oci://charts.example.com/kiri-agent", "agent_url": "https://edge.example.com", "code_hours": 24})

	case p == "/v1/orgs/7/deck/clusters" && r.Method == "GET":
		items := []apiCluster{}
		for _, c := range f.clusters {
			items = append(items, *c)
		}
		sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
		writeJSON(w, 200, map[string]any{"items": items})
	case p == "/v1/orgs/7/deck/clusters" && r.Method == "POST":
		c := &apiCluster{ID: f.id(), Labels: map[string]string{}, AddedBy: "ada", CreatedAt: fakeTimestamp, Status: statusWaiting, ManagedBy: managed}
		if !get("name", &c.Name) {
			c.Name, c.NamePending = fmt.Sprintf("cluster-%06x", c.ID), true
		}
		for _, x := range f.clusters {
			if x.Name == c.Name {
				refuse(w, 409, "the team already has a cluster by that name")
				return
			}
		}
		get("labels", &c.Labels)
		if c.Labels == nil {
			c.Labels = map[string]string{}
		}
		if c.Labels["env"] == "prod" { // the team's "prod" cluster template adds a label
			c.Labels["tier"] = "gold"
		}
		var note string
		get("note", &note)
		c.Note = cleanNote(note)
		f.clusters[c.ID] = c
		code := f.newCode(c)
		out := *c
		out.JoinCode = code
		writeJSON(w, 201, out)
	case reCluster.MatchString(p):
		id, _ := strconv.ParseInt(reCluster.FindStringSubmatch(p)[1], 10, 64)
		c := f.clusters[id]
		if c == nil {
			refuse(w, 404, "no such cluster")
			return
		}
		switch r.Method {
		case "GET":
			f.reads[id]++
			if n := f.connectAfter[id]; n > 0 && f.reads[id] >= n {
				f.connect(id, "")
			}
			writeJSON(w, 200, c)
		case "PATCH":
			var name, note string
			if get("name", &name) {
				c.Name, c.NamePending = name, false
			}
			if get("note", &note) {
				c.Note = cleanNote(note)
			}
			var labels map[string]string
			if get("labels", &labels) {
				c.Labels = labels
			}
			if managed != "" {
				c.ManagedBy = managed
			}
			writeJSON(w, 200, c)
		case "DELETE":
			delete(f.clusters, id)
			for bid, b := range f.bindings {
				if b.Scope.Kind == "cluster" && *b.Scope.ID == id {
					delete(f.bindings, bid)
				}
			}
			w.WriteHeader(204)
		}
	case reJoinCode.MatchString(p) && r.Method == "POST":
		id, _ := strconv.ParseInt(reJoinCode.FindStringSubmatch(p)[1], 10, 64)
		c := f.clusters[id]
		if c == nil {
			refuse(w, 404, "no such cluster")
			return
		}
		code := f.newCode(c)
		writeJSON(w, 201, apiJoinCode{Code: code, ClusterID: id, ExpiresAt: *c.JoinExpiresAt})

	case p == "/v1/orgs/7/deck/access/roles" && r.Method == "GET":
		items := []apiRole{}
		for _, b := range fakeBuiltins {
			items = append(items, apiRole{ID: b, Name: strings.ToUpper(b[:1]) + b[1:], Builtin: true, Allows: []string{"view"}, ClusterRole: "kiri:" + b, Bindings: f.held(b)})
		}
		ids := make([]string, 0, len(f.roles))
		for id := range f.roles {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			role := *f.roles[id]
			role.Bindings = f.held(id)
			items = append(items, role)
		}
		writeJSON(w, 200, map[string]any{"items": items})
	case p == "/v1/orgs/7/deck/access/roles" && r.Method == "POST":
		var in roleCreate
		get("name", &in.Name)
		get("about", &in.About)
		get("allows", &in.Allows)
		id := strings.Trim(nonSlugChars.ReplaceAllString(strings.ToLower(strings.TrimSpace(in.Name)), "-"), "-")
		if f.roles[id] != nil || slices.Contains(fakeBuiltins, id) {
			refuse(w, 409, "the team already has a role by that name")
			return
		}
		by := "ada"
		role := &apiRole{ID: id, Name: strings.TrimSpace(in.Name), About: strings.TrimSpace(in.About), Allows: verbOrder(in.Allows), ClusterRole: "kiri:" + id, CreatedBy: &by, ManagedBy: managed}
		f.roles[id] = role
		writeJSON(w, 201, role)
	case reRole.MatchString(p):
		id := reRole.FindStringSubmatch(p)[1]
		role := f.roles[id]
		if role == nil {
			refuse(w, 404, "no such role")
			return
		}
		switch r.Method {
		case "PATCH":
			var about string
			var allows []string
			if get("about", &about) {
				role.About = strings.TrimSpace(about)
			}
			if get("allows", &allows) {
				role.Allows = verbOrder(allows)
			}
			writeJSON(w, 200, role)
		case "DELETE":
			if n := f.held(id); n > 0 {
				refuse(w, 409, fmt.Sprintf("%d bindings still give this role; remove them first", n))
				return
			}
			delete(f.roles, id)
			w.WriteHeader(204)
		}

	case p == "/v1/orgs/7/deck/access/bindings" && r.Method == "GET":
		items := []apiBinding{}
		for _, b := range f.bindings {
			items = append(items, *b)
		}
		writeJSON(w, 200, map[string]any{"items": items})
	case p == "/v1/orgs/7/deck/access/bindings" && r.Method == "POST":
		var in bindingCreate
		get("who", &in.Who)
		get("role", &in.Role)
		get("scope", &in.Scope)
		get("expires_at", &in.ExpiresAt)
		b := &apiBinding{ID: f.id(), Role: in.Role, By: "ada", At: fakeTimestamp, ManagedBy: managed}
		b.Who.Kind, b.Who.Name = in.Who.Kind, strings.ToLower(in.Who.Name)
		b.Scope.Kind, b.Scope.ID = in.Scope.Kind, in.Scope.ID
		switch in.Scope.Kind {
		case "cluster":
			c := f.clusters[*in.Scope.ID]
			if c == nil {
				refuse(w, 404, "no such cluster")
				return
			}
			b.Scope.Name = c.Name
		case "project":
			pr := f.projects[*in.Scope.ID]
			if pr == nil {
				refuse(w, 404, "no such project")
				return
			}
			b.Scope.Name = pr.Name
		}
		if !slices.Contains(fakeBuiltins, in.Role) && f.roles[in.Role] == nil {
			refuse(w, 422, "role is one of the team's roles")
			return
		}
		if in.ExpiresAt != nil {
			t, err := time.Parse(time.RFC3339, *in.ExpiresAt)
			if err != nil {
				refuse(w, 422, "expires_at is a time such as 2026-12-31T18:00:00Z")
				return
			}
			s := t.UTC().Format(time.RFC3339)
			b.ExpiresAt = &s
		}
		f.bindings[b.ID] = b
		writeJSON(w, 201, b)
	case reBinding.MatchString(p) && r.Method == "DELETE":
		id, _ := strconv.ParseInt(reBinding.FindStringSubmatch(p)[1], 10, 64)
		if f.bindings[id] == nil {
			refuse(w, 404, "no such binding")
			return
		}
		delete(f.bindings, id)
		w.WriteHeader(204)

	case p == "/v1/orgs/7/deck/projects" && r.Method == "POST":
		pr := &apiProject{ID: f.id(), CreatedBy: "ada", CreatedAt: fakeTimestamp, ManagedBy: managed}
		get("name", &pr.Name)
		get("description", &pr.Description)
		get("isolation", &pr.Isolation)
		var parts []partInput
		get("parts", &parts)
		if msg := f.setParts(pr, parts); msg != "" {
			refuse(w, 400, msg)
			return
		}
		pr.Description = strings.TrimSpace(pr.Description)
		f.projects[pr.ID] = pr
		writeJSON(w, 200, pr)
	case reProject.MatchString(p):
		id, _ := strconv.ParseInt(reProject.FindStringSubmatch(p)[1], 10, 64)
		pr := f.projects[id]
		if pr == nil {
			refuse(w, 404, "no such project")
			return
		}
		switch r.Method {
		case "GET":
			writeJSON(w, 200, pr)
		case "PATCH":
			var desc string
			if get("description", &desc) {
				pr.Description = strings.TrimSpace(desc)
			}
			get("isolation", &pr.Isolation)
			var parts []partInput
			if get("parts", &parts) {
				if msg := f.setParts(pr, parts); msg != "" {
					refuse(w, 400, msg)
					return
				}
			}
			if managed != "" {
				pr.ManagedBy = managed
			}
			writeJSON(w, 200, pr)
		case "DELETE":
			delete(f.projects, id)
			w.WriteHeader(204)
		}
	default:
		refuse(w, 404, "Not Found")
	}
}

func (f *fakeKiri) newCode(c *apiCluster) string {
	f.codes++
	exp := time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)
	c.JoinExpiresAt = &exp
	if c.Status != statusConnected {
		c.Status = statusWaiting
	}
	return fmt.Sprintf("kdj_code%d", f.codes)
}

func (f *fakeKiri) held(role string) int64 {
	var n int64
	for _, b := range f.bindings {
		if b.Role == role {
			n++
		}
	}
	return n
}

// setParts stores a project's shares sorted by cluster id, as Kiri lists them.
func (f *fakeKiri) setParts(pr *apiProject, in []partInput) string {
	parts := []apiPart{}
	for _, x := range in {
		c := f.clusters[x.ClusterID]
		if c == nil {
			return "no such cluster"
		}
		parts = append(parts, apiPart{ClusterID: x.ClusterID, Cluster: c.Name, Namespaces: x.Namespaces,
			CPU: apiQuota{Limit: x.CPU}, MemoryGB: apiQuota{Limit: x.MemoryGB}, Pods: apiQuota{Limit: float64(x.Pods)}})
	}
	sort.Slice(parts, func(i, j int) bool { return parts[i].ClusterID < parts[j].ClusterID })
	pr.Parts = parts
	return ""
}

func verbOrder(in []string) []string {
	out := []string{}
	for _, v := range verbs {
		if slices.Contains(in, v) {
			out = append(out, v)
		}
	}
	return out
}

// expire makes a cluster's join codes run out, as a day passing would.
func (f *fakeKiri) expire(id int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.clusters[id]
	c.Status, c.JoinExpiresAt = statusExpired, nil
}

// connect is the agent joining: it may name the cluster, and it reports.
func (f *fakeKiri) connect(id int64, agentName string) {
	c := f.clusters[id]
	at := "2026-12-05T10:05:00Z"
	k3s, v := "k3s", "v1.31.4+k3s1"
	c.Status, c.ConnectedAt, c.JoinExpiresAt, c.Provider, c.KubernetesVersion, c.APIHost = statusConnected, &at, nil, &k3s, &v, "203.0.113.10:6443"
	if agentName != "" && c.NamePending {
		c.Name, c.NamePending = agentName, false
	}
}

func (f *fakeKiri) connectLocked(id int64, agentName string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.connect(id, agentName)
}

func (f *fakeKiri) clusterByName(name string) *apiCluster {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.clusters {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func (f *fakeKiri) providerBlock() string {
	return fmt.Sprintf("provider \"kiri\" {\n  endpoint = %q\n  token    = \"ks_test\"\n  team     = \"acme\"\n}\n", f.srv.URL)
}
