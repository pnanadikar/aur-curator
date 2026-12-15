package domain

// PackageName is a package's natural key — its actual name (e.g.
// "yay"). There is no separate surrogate ID; PackageName is the sole
// identifier used everywhere a package is referenced.
type PackageName string

// ReviewID identifies a Review.
type ReviewID string

// FindingID identifies a Finding.
type FindingID string

// RiskAssessmentID identifies a RiskAssessment.
type RiskAssessmentID string

// BuildID identifies a Build.
type BuildID string

// ArtifactID identifies an Artifact.
type ArtifactID string

// WorkspaceID identifies a workspace. Only PolicyConfig.WorkspaceID uses
// it, and only test fixtures set it: there is no Workspace struct
// (domain.md § Identifiers, #407).
type WorkspaceID string

// PolicyConfigID identifies a PolicyConfig.
type PolicyConfigID string
