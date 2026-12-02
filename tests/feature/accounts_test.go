package feature_test

import (
	"context"
	"strings"
	"testing"

	"app/accounts"
	"app/models"
	"app/tests"

	"go.laravel.com/hash"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
)

func TestCreateAccountNormalizesIdentityAndHashesPassword(t *testing.T) {
	client := tests.New(t)
	password := "  household password  "
	user, err := accounts.Create(client.Context(), "  Test Person  ", "  TEST@Example.com  ", password)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := model.Find[models.User](client.Context(), user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Name != "Test Person" || stored.Email != "test@example.com" {
		t.Fatalf("unexpected normalized identity: name=%q email=%q", stored.Name, stored.Email)
	}
	if stored.Password == password || !hash.Check(password, stored.Password) || hash.Check(strings.TrimSpace(password), stored.Password) {
		t.Fatal("stored password must be hashed without trimming the supplied password")
	}
	if stored.ID == 0 || stored.CreatedAt.IsZero() || stored.UpdatedAt.IsZero() {
		t.Fatal("created account must have a persistent identity and timestamps")
	}
}

func TestCreateAccountRejectsInvalidInputBeforeAccessingApplication(t *testing.T) {
	for _, test := range []struct {
		name, displayName, email, password string
	}{
		{"empty name", " \t ", "valid@example.com", "a long password"},
		{"long name", strings.Repeat("界", 81), "valid@example.com", "a long password"},
		{"missing email", "Person", "", "a long password"},
		{"invalid email", "Person", "not-an-email", "a long password"},
		{"display address", "Person", "Person <valid@example.com>", "a long password"},
		{"multiple addresses", "Person", "a@example.com,b@example.com", "a long password"},
		{"email newline", "Person", "valid@example.com\nOther: value", "a long password"},
		{"short password", "Person", "valid@example.com", "12345678901"},
		{"short unicode password", "Person", "valid@example.com", strings.Repeat("界", 11)},
		{"long password", "Person", "valid@example.com", strings.Repeat("a", 73)},
		{"long unicode password", "Person", "valid@example.com", strings.Repeat("界", 25)},
	} {
		t.Run(test.name, func(t *testing.T) {
			user, err := accounts.Create(context.Background(), test.displayName, test.email, test.password)
			if err == nil || user.ID != 0 {
				t.Fatal("invalid input must fail before hashing or database access")
			}
			if strings.Contains(err.Error(), test.password) {
				t.Fatal("validation error includes password input")
			}
		})
	}
}

func TestCreateAccountAcceptsBoundaryLengths(t *testing.T) {
	client := tests.New(t)
	for _, test := range []struct{ name, email, password string }{
		{strings.Repeat("界", 80), "long-name@example.com", strings.Repeat("a", 72)},
		{"Unicode password", "unicode@example.com", strings.Repeat("界", 12)},
	} {
		if _, err := accounts.Create(client.Context(), test.name, test.email, test.password); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCreateAccountDuplicateEmailPreservesExistingAccount(t *testing.T) {
	client := tests.New(t)
	first, err := accounts.Create(client.Context(), "Original Person", "Original@Example.com", "original password")
	if err != nil {
		t.Fatal(err)
	}
	duplicate, err := accounts.Create(client.Context(), "Replacement Person", " ORIGINAL@example.com ", "replacement password")
	if err == nil || duplicate.ID != 0 {
		t.Fatal("duplicate normalized email must fail")
	}
	stored, err := model.Find[models.User](client.Context(), first.ID)
	if err != nil {
		t.Fatal(err)
	}
	count, err := model.Query[models.User]().Count(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 || stored.Name != first.Name || stored.Password != first.Password || !hash.Check("original password", stored.Password) {
		t.Fatal("duplicate provisioning changed the existing account")
	}
}

func TestCreateAccountCommandUsesHiddenPasswordPrompt(t *testing.T) {
	client := tests.New(t)
	password := "command test password"
	client.Command("homebase:user",
		laraveltest.Answer("Name", "Command Person"),
		laraveltest.Answer("Email", "Command@Example.com"),
		laraveltest.Answer("Password", password),
	).AssertSuccessful().AssertErrorOutputContains("Account created.").AssertOutputMissing(password).AssertErrorOutputMissing(password)
	stored, err := model.Query[models.User]().WhereEq("email", "command@example.com").First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !hash.Check(password, stored.Password) {
		t.Fatal("command did not persist the supplied password hash")
	}
}
