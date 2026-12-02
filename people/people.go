// Package people manages stable household attribution identities.
package people

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/web"

	"app/devices"
	"app/models"
)

var ErrConflict = errors.New("the person was changed or archived by another request")

func List(ctx context.Context, includeArchived bool) ([]models.Person, error) {
	if err := devices.RequireRead(ctx); err != nil {
		return nil, err
	}
	query := model.Query[models.Person]().WhereEq("household_id", int64(1))
	if !includeArchived {
		query = query.WhereNull("archived_at")
	}
	return query.OrderBy("name").OrderBy("id").Get(ctx)
}

// Find includes archived people so historical references remain resolvable.
func Find(ctx context.Context, id int64) (models.Person, error) {
	if err := devices.RequireRead(ctx); err != nil {
		return models.Person{}, err
	}
	return find(ctx, id)
}

func Create(ctx context.Context, name string) (models.Person, error) {
	if err := auth.Authorize(ctx, models.ManageHousehold()); err != nil {
		return models.Person{}, err
	}
	name, fields := validateName(name)
	if len(fields) != 0 {
		return models.Person{}, &web.InputError{Fields: fields}
	}
	person := models.Person{HouseholdID: 1, Name: name}
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if _, err := model.Find[models.Household](ctx, int64(1)); err != nil {
			return err
		}
		return model.Create(ctx, &person)
	})
	if err != nil {
		return models.Person{}, err
	}
	return person, nil
}

func Update(ctx context.Context, id, version int64, name string) (models.Person, error) {
	if err := auth.Authorize(ctx, models.ManageHousehold()); err != nil {
		return models.Person{}, err
	}
	name, fields := validateName(name)
	if version < 1 {
		fields = append(fields, versionError())
	}
	if len(fields) != 0 {
		return models.Person{}, &web.InputError{Fields: fields}
	}
	var person models.Person
	err := db.Transaction(ctx, func(ctx context.Context) error {
		changed, err := model.Query[models.Person]().WhereEq("household_id", int64(1)).WhereEq("id", id).
			WhereEq("version", version).WhereNull("archived_at").
			Update(ctx, db.Values{"name": name, "version": db.Raw("version + 1")})
		if err != nil {
			return err
		}
		person, err = find(ctx, id)
		if err != nil {
			return err
		}
		if changed != 1 {
			return ErrConflict
		}
		return nil
	})
	if err != nil {
		return models.Person{}, err
	}
	return person, nil
}

func Archive(ctx context.Context, id, version int64) error {
	if err := auth.Authorize(ctx, models.ManageHousehold()); err != nil {
		return err
	}
	if version < 1 {
		return &web.InputError{Fields: validation.Errors{versionError()}}
	}
	return db.Transaction(ctx, func(ctx context.Context) error {
		changed, err := model.Query[models.Person]().WhereEq("household_id", int64(1)).WhereEq("id", id).
			WhereEq("version", version).WhereNull("archived_at").
			Update(ctx, db.Values{"archived_at": date.Now(ctx).UTC(), "version": db.Raw("version + 1")})
		if err != nil {
			return err
		}
		if changed == 1 {
			return nil
		}
		if _, err := find(ctx, id); err != nil {
			return err
		}
		return ErrConflict
	})
}

func find(ctx context.Context, id int64) (models.Person, error) {
	return model.Query[models.Person]().WhereEq("household_id", int64(1)).Find(ctx, id)
}

func validateName(name string) (string, validation.Errors) {
	name = strings.TrimSpace(name)
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) < 1 || utf8.RuneCountInString(name) > 80 {
		return name, validation.Errors{{Field: "name", Messages: []string{"Use a name between 1 and 80 characters."}}}
	}
	return name, nil
}

func versionError() validation.FieldError {
	return validation.FieldError{Field: "version", Messages: []string{"Use a valid person version."}}
}
