package model

// DeveloperIdentity is the non-secret subset of a single developer grant.
type DeveloperIdentity struct {
	ID          string
	Label       string
	Environment string
	Services    []string
	Expires     int64
	Logs        bool
	Diagnostics bool
	Metadata    bool
	Propose     bool
}
