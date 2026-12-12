package credentials

// The existing keychain namespace must remain stable across product renames.
const service = "Course Generator"

type Store interface {
	Set(name, value string) error
	Get(name string) (string, error)
	Delete(name string) error
}

func New() Store { return platformStore{} }
