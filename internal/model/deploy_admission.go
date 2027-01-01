package model

// DeployAdmission describes whether this controller can accept a new deployment.
// No service names or process details are exposed to callers.
type DeployAdmission struct {
	Status   string `json:"status"`
	Reason   string `json:"reason"`
	Enforced bool   `json:"enforced"`
}
