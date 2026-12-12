package auth

import "context"

// Person is a user as other parts of a service show them.
type Person struct {
	// ID is the Subject of the user's principals.
	ID, Name string
}

// Directory looks up the service's users, whichever module signs them in:
// auth/local's Users (passwords in the app's database) or auth/oidc's OIDC
// (with WithUserStore: everyone who has signed in). Code that shows or
// picks people should need only this.
type Directory interface {
	// People returns the users with ids. Unknown ids are left out.
	People(ctx context.Context, ids []string) (map[string]Person, error)
	// SearchPeople finds users whose name contains q, ignoring case, at
	// most limit of them, by name.
	SearchPeople(ctx context.Context, q string, limit int) ([]Person, error)
	// SignInURL is where a browser goes to sign in, taking a return_to
	// query parameter with the path to come back to. It is empty when
	// users sign in with a username and password instead.
	SignInURL() string
}
