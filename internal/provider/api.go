package provider

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
)

// apiCluster is a cluster as Kiri Cloud sends it: where it is, never a way in.
type apiCluster struct {
	ID                int64             `json:"id"`
	Name              string            `json:"name"`
	APIHost           string            `json:"api_host"`
	Provider          *string           `json:"provider"`
	KubernetesVersion *string           `json:"kubernetes_version"`
	Labels            map[string]string `json:"labels"`
	Note              string            `json:"note"`
	AddedBy           string            `json:"added_by"`
	CreatedAt         string            `json:"created_at"`
	Status            string            `json:"status"`
	ConnectedAt       *string           `json:"connected_at"`
	NamePending       bool              `json:"name_pending"`
	JoinExpiresAt     *string           `json:"join_expires_at"`
	ManagedBy         string            `json:"managed_by"`
	// JoinCode is only in the answer to making the cluster.
	JoinCode string `json:"join_code"`
}

type clusterCreate struct {
	Name   *string           `json:"name,omitempty"`
	Labels map[string]string `json:"labels"`
	Note   string            `json:"note"`
}

type clusterPatch struct {
	Name   *string            `json:"name,omitempty"`
	Labels *map[string]string `json:"labels,omitempty"`
	Note   *string            `json:"note,omitempty"`
}

type apiJoinCode struct {
	Code      string `json:"code"`
	ClusterID int64  `json:"cluster_id"`
	ExpiresAt string `json:"expires_at"`
}

type apiConnect struct {
	Chart     string `json:"chart"`
	AgentURL  string `json:"agent_url"`
	CodeHours int64  `json:"code_hours"`
	CAPEM     string `json:"ca_pem"`
	HostIP    string `json:"host_ip"`
}

func (c *Client) CreateCluster(ctx context.Context, in clusterCreate) (apiCluster, error) {
	var out apiCluster
	return out, c.call(ctx, http.MethodPost, c.deckPath("/clusters"), in, &out, true)
}

func (c *Client) GetCluster(ctx context.Context, id int64) (apiCluster, error) {
	var out apiCluster
	return out, c.call(ctx, http.MethodGet, c.deckPath(fmt.Sprintf("/clusters/%d", id)), nil, &out, false)
}

func (c *Client) ListClusters(ctx context.Context) ([]apiCluster, error) {
	var out struct {
		Items []apiCluster `json:"items"`
	}
	return out.Items, c.call(ctx, http.MethodGet, c.deckPath("/clusters"), nil, &out, false)
}

func (c *Client) UpdateCluster(ctx context.Context, id int64, in clusterPatch) (apiCluster, error) {
	var out apiCluster
	return out, c.call(ctx, http.MethodPatch, c.deckPath(fmt.Sprintf("/clusters/%d", id)), in, &out, true)
}

func (c *Client) DeleteCluster(ctx context.Context, id int64) error {
	return c.call(ctx, http.MethodDelete, c.deckPath(fmt.Sprintf("/clusters/%d", id)), nil, nil, false)
}

func (c *Client) NewJoinCode(ctx context.Context, id int64) (apiJoinCode, error) {
	var out apiJoinCode
	return out, c.call(ctx, http.MethodPost, c.deckPath(fmt.Sprintf("/clusters/%d/agent/join-code", id)), nil, &out, false)
}

func (c *Client) Connect(ctx context.Context) (apiConnect, error) {
	var out apiConnect
	return out, c.call(ctx, http.MethodGet, c.deckPath("/agent/connect"), nil, &out, false)
}

// apiRole is a Deck role: built in, or the team's own.
type apiRole struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Builtin     bool     `json:"builtin"`
	About       string   `json:"about"`
	Allows      []string `json:"allows"`
	ClusterRole string   `json:"cluster_role"`
	CreatedBy   *string  `json:"created_by"`
	Bindings    int64    `json:"bindings"`
	ManagedBy   string   `json:"managed_by"`
}

type roleCreate struct {
	Name   string   `json:"name"`
	About  string   `json:"about"`
	Allows []string `json:"allows"`
}

type rolePatch struct {
	About  *string   `json:"about,omitempty"`
	Allows *[]string `json:"allows,omitempty"`
}

func (c *Client) ListRoles(ctx context.Context) ([]apiRole, error) {
	var out struct {
		Items []apiRole `json:"items"`
	}
	return out.Items, c.call(ctx, http.MethodGet, c.deckPath("/access/roles"), nil, &out, false)
}

// GetRole reads one role from the list (there is no single-role route); a 404 APIError when it's gone.
func (c *Client) GetRole(ctx context.Context, id string) (apiRole, error) {
	all, err := c.ListRoles(ctx)
	if err != nil {
		return apiRole{}, err
	}
	for _, r := range all {
		if r.ID == id {
			return r, nil
		}
	}
	return apiRole{}, &APIError{Status: http.StatusNotFound, Message: "no such role"}
}

func (c *Client) CreateRole(ctx context.Context, in roleCreate) (apiRole, error) {
	var out apiRole
	return out, c.call(ctx, http.MethodPost, c.deckPath("/access/roles"), in, &out, true)
}

func (c *Client) UpdateRole(ctx context.Context, id string, in rolePatch) (apiRole, error) {
	var out apiRole
	return out, c.call(ctx, http.MethodPatch, c.deckPath("/access/roles/"+url.PathEscape(id)), in, &out, true)
}

func (c *Client) DeleteRole(ctx context.Context, id string) error {
	return c.call(ctx, http.MethodDelete, c.deckPath("/access/roles/"+url.PathEscape(id)), nil, nil, false)
}

// apiBinding is a role given to a person or group on the team, a cluster or a project.
type apiBinding struct {
	ID  int64 `json:"id"`
	Who struct {
		Kind string `json:"kind"`
		Name string `json:"name"`
	} `json:"who"`
	Role  string `json:"role"`
	Scope struct {
		Kind string `json:"kind"`
		ID   *int64 `json:"id"`
		Name string `json:"name"`
	} `json:"scope"`
	By        string  `json:"by"`
	At        string  `json:"at"`
	ExpiresAt *string `json:"expires_at"`
	ManagedBy string  `json:"managed_by"`
}

type bindingSubject struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

type bindingScope struct {
	Kind string `json:"kind"`
	ID   *int64 `json:"id,omitempty"`
}

type bindingCreate struct {
	Who       bindingSubject `json:"who"`
	Role      string         `json:"role"`
	Scope     bindingScope   `json:"scope"`
	ExpiresAt *string        `json:"expires_at,omitempty"`
}

func (c *Client) CreateBinding(ctx context.Context, in bindingCreate) (apiBinding, error) {
	var out apiBinding
	return out, c.call(ctx, http.MethodPost, c.deckPath("/access/bindings"), in, &out, true)
}

// GetBinding reads one live binding from the list; a 404 APIError when it was removed or ran out.
func (c *Client) GetBinding(ctx context.Context, id int64) (apiBinding, error) {
	var out struct {
		Items []apiBinding `json:"items"`
	}
	if err := c.call(ctx, http.MethodGet, c.deckPath("/access/bindings"), nil, &out, false); err != nil {
		return apiBinding{}, err
	}
	for _, b := range out.Items {
		if b.ID == id {
			return b, nil
		}
	}
	return apiBinding{}, &APIError{Status: http.StatusNotFound, Message: "no such binding"}
}

func (c *Client) DeleteBinding(ctx context.Context, id int64) error {
	return c.call(ctx, http.MethodDelete, c.deckPath(fmt.Sprintf("/access/bindings/%d", id)), nil, nil, false)
}

// apiProject is a group of namespaces across clusters, with quotas and network isolation.
type apiProject struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Isolation   bool      `json:"isolation"`
	Parts       []apiPart `json:"parts"`
	CreatedBy   string    `json:"created_by"`
	CreatedAt   string    `json:"created_at"`
	ManagedBy   string    `json:"managed_by"`
}

type apiQuota struct {
	Used  float64 `json:"used"`
	Limit float64 `json:"limit"`
}

type apiPart struct {
	ClusterID  int64    `json:"cluster_id"`
	Cluster    string   `json:"cluster"`
	Namespaces []string `json:"namespaces"`
	CPU        apiQuota `json:"cpu"`
	MemoryGB   apiQuota `json:"memory_gb"`
	Pods       apiQuota `json:"pods"`
}

type partInput struct {
	ClusterID  int64    `json:"cluster_id"`
	Namespaces []string `json:"namespaces"`
	CPU        float64  `json:"cpu"`
	MemoryGB   float64  `json:"memory_gb"`
	Pods       int64    `json:"pods"`
}

type projectCreate struct {
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Isolation   bool        `json:"isolation"`
	Parts       []partInput `json:"parts"`
}

type projectPatch struct {
	Description string      `json:"description"`
	Isolation   bool        `json:"isolation"`
	Parts       []partInput `json:"parts"`
}

func (c *Client) CreateProject(ctx context.Context, in projectCreate) (apiProject, error) {
	var out apiProject
	return out, c.call(ctx, http.MethodPost, c.deckPath("/projects"), in, &out, true)
}

func (c *Client) GetProject(ctx context.Context, id int64) (apiProject, error) {
	var out apiProject
	return out, c.call(ctx, http.MethodGet, c.deckPath(fmt.Sprintf("/projects/%d", id)), nil, &out, false)
}

func (c *Client) UpdateProject(ctx context.Context, id int64, in projectPatch) (apiProject, error) {
	var out apiProject
	return out, c.call(ctx, http.MethodPatch, c.deckPath(fmt.Sprintf("/projects/%d", id)), in, &out, true)
}

func (c *Client) DeleteProject(ctx context.Context, id int64) error {
	return c.call(ctx, http.MethodDelete, c.deckPath(fmt.Sprintf("/projects/%d", id)), nil, nil, false)
}
