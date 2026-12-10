package devrouter

type APIError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type MessageResponse struct {
	Message string `json:"message"`
}

type StackListResponse struct {
	Stacks []StackSummary `json:"stacks"`
}

type StackSummary struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Source       string `json:"source"`
	Domain       string `json:"domain"`
	ServiceCount int    `json:"serviceCount"`
	// LastUpAt is stored as string to avoid unnecessary parsing/formatting round-trips
	LastUpAt string `json:"lastUpAt"`
}

type StackResponse struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	RepoPath        string `json:"repoPath"`
	Source          string `json:"source"`
	Domain          string `json:"domain"`
	ComposeFilePath string `json:"composeFilePath"`
	// Timestamps are stored as string to avoid unnecessary parsing/formatting round-trips
	LastUpAt   string            `json:"lastUpAt"`
	LastDownAt string            `json:"lastDownAt,omitempty"`
	Services   []ServiceResponse `json:"services"`
}

type ServiceResponse struct {
	Name           string            `json:"name"`
	WorkspacePath  string            `json:"workspacePath"`
	Host           string            `json:"host"`
	URL            string            `json:"url"`
	Port           int               `json:"port"`
	ComposeService string            `json:"composeService"`
	HealthCheck    HealthCheckConfig `json:"healthCheck,omitempty"`
	Kind           string            `json:"kind,omitempty"`
}

type HealthResponse struct {
	Status    string `json:"status"`
	Docker    bool   `json:"docker"`
	Timestamp string `json:"timestamp"`
}

type LogMessage struct {
	Type      string `json:"type"`
	Service   string `json:"service,omitempty"`
	Timestamp string `json:"timestamp"`
	Content   string `json:"content"`
}

type ServiceHealthStatus struct {
	Name string `json:"name"`
	// ComposeService is the Compose service key, the name that dependency
	// graph nodes, env items and stats use.
	ComposeService string `json:"composeService"`
	Status         string `json:"status"` // "healthy", "unhealthy", "unknown"
	// ContainerState is "running", another lowercase Docker container state
	// such as "exited", "unknown", or "not_found" (see ContainerStateRunning).
	ContainerState string `json:"containerState"`
	URL            string `json:"url"`
	Latency        int    `json:"latency"` // in milliseconds
	CheckedAt      string `json:"checkedAt"`
}

type StackHealthResponse struct {
	StackID   string                `json:"stackId"`
	Services  []ServiceHealthStatus `json:"services"`
	CheckedAt string                `json:"checkedAt"`
}

type ConfigFileResponse struct {
	Path    string `json:"path"`
	Content string `json:"content"`
	Type    string `json:"type"` // "compose", "devrouter"
}

type InitConfigRequest struct {
	Stack  string `json:"stack,omitempty"`
	Domain string `json:"domain,omitempty"`
	Force  bool   `json:"force,omitempty"`
}

type InitConfigResponse struct {
	OutputPath    string   `json:"outputPath"`
	Content       string   `json:"content"`
	Warnings      []string `json:"warnings"`
	ApplyAllowed  bool     `json:"applyAllowed"`
	RequiresForce bool     `json:"requiresForce"`
	Source        string   `json:"source"`
	Applied       bool     `json:"applied,omitempty"`
}

type EnvVarItem struct {
	Service string `json:"service"`
	Name    string `json:"name"`
	Value   string `json:"value"`
}

type EnvResponse struct {
	StackID string       `json:"stackId"`
	Env     []EnvVarItem `json:"env"`
}

type HistoryEventsResponse struct {
	StackID string         `json:"stackId"`
	Events  []HistoryEvent `json:"events"`
}

type HistoryStatsResponse struct {
	StackID string       `json:"stackId"`
	Stats   []StatsEntry `json:"stats"`
	Range   string       `json:"range"`
}
