package git

import "context"

// Forge abstracts remote repository hosting.
type Forge interface {
	CreateRepository(ctx context.Context, name string) (cloneURL string, err error)
	DeleteRepository(ctx context.Context, name string) error
	// ListRepositories returns every repository of the organization (#631).
	ListRepositories(ctx context.Context) ([]RemoteRepository, error)
}

// RemoteRepository is one repository of the organization, as the forge
// describes it.
type RemoteRepository struct {
	Name  string `json:"name"`
	Empty bool   `json:"empty"` // nothing has been pushed to it
}
