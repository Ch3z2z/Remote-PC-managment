package agentsetup

const ConfigName = "station-agent.json"

type Config struct {
	ServerURL       string `json:"server_url"`
	EnrollmentToken string `json:"enrollment_token"`
	RequireMTLS     bool   `json:"require_mtls,omitempty"`
}
