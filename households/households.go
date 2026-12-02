// Package households owns the singleton household's setup rules.
package households

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/web"

	"app/models"
)

var ErrAlreadyConfigured = errors.New("the household is already configured")

type SetupInput struct {
	Name          string
	Timezone      string
	CreateProfile bool
}

// Current returns nil when setup has not created a household yet.
func Current(ctx context.Context) (*models.Household, error) {
	household, err := model.Find[models.Household](ctx, int64(1))
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &household, nil
}

// Setup creates the household exactly once. Account authorization precedes all
// validation and writes; selecting a person does not participate in this check.
func Setup(ctx context.Context, input SetupInput) (models.Household, error) {
	if err := auth.Authorize(ctx, models.ManageHousehold()); err != nil {
		return models.Household{}, err
	}
	input.Name = strings.TrimSpace(input.Name)
	input.Timezone = strings.TrimSpace(input.Timezone)
	var fields validation.Errors
	if !utf8.ValidString(input.Name) || utf8.RuneCountInString(input.Name) < 1 || utf8.RuneCountInString(input.Name) > 80 {
		fields = append(fields, validation.FieldError{Field: "name", Messages: []string{"Use a household name between 1 and 80 characters."}})
	}
	_, zoneErr := time.LoadLocation(input.Timezone)
	if input.Timezone == "" || input.Timezone == "Local" || len(input.Timezone) > 255 || zoneErr != nil {
		fields = append(fields, validation.FieldError{Field: "timezone", Messages: []string{"Choose a valid named time zone, such as America/New_York or UTC."}})
	}
	if len(fields) != 0 {
		return models.Household{}, &web.InputError{Fields: fields}
	}

	// Snapshot the account fields: model.Update on the auth user pointer would
	// mutate request state and race if an immutable test context is shared.
	actor := models.CurrentUser(ctx)
	actorID, actorName := actor.ID, actor.Name
	household := models.Household{ID: 1, Name: input.Name, Timezone: input.Timezone, Version: 1}
	err := db.Transaction(ctx, func(ctx context.Context) error {
		// The fixed primary key arbitrates concurrent setup attempts. A check
		// for absence or a lock on an absent row cannot replace this insert.
		if err := model.Create(ctx, &household); err != nil {
			if db.IsUniqueViolation(err) {
				return ErrAlreadyConfigured
			}
			return err
		}
		if !input.CreateProfile {
			return nil
		}
		person := models.Person{HouseholdID: household.ID, Name: actorName}
		if err := model.Create(ctx, &person); err != nil {
			return err
		}
		changed, err := model.Query[models.User]().WhereEq("id", actorID).
			Update(ctx, db.Values{"person_id": person.ID})
		if err != nil {
			return err
		}
		if changed != 1 {
			return errors.New("the administrator account is no longer available")
		}
		return nil
	})
	if err != nil {
		return models.Household{}, err
	}
	return household, nil
}
