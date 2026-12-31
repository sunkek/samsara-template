package postgresql

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/sunkek/mishap"
	pgcmp "github.com/sunkek/samsara-components/postgresql"

	"github.com/sunkek/samsara-template/backend/internal/common/e"
	"github.com/sunkek/samsara-template/backend/internal/domain/note/model"
)

type Adapter struct {
	pg *pgcmp.Component
}

func New(pg *pgcmp.Component) *Adapter {
	return &Adapter{pg: pg}
}

func (a *Adapter) Insert(ctx context.Context, n model.Note) (model.Note, error) {
	const q = `
		INSERT INTO notes (id, title, body, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, title, body, created_at, updated_at`
	var out model.Note
	if err := a.pg.Get(ctx, &out, q, n.ID, n.Title, n.Body, n.CreatedAt, n.UpdatedAt); err != nil {
		return model.Note{}, mishap.Wrap(err, "insert note")
	}
	return out, nil
}

func (a *Adapter) List(ctx context.Context) ([]model.Note, error) {
	const q = `SELECT id, title, body, created_at, updated_at FROM notes ORDER BY created_at DESC`
	// Not a nil slice: that would encode as null, and the API promises a list.
	out := []model.Note{}
	if err := a.pg.Select(ctx, &out, q); err != nil {
		return nil, mishap.Wrap(err, "list notes")
	}
	return out, nil
}

func (a *Adapter) Get(ctx context.Context, id string) (model.Note, error) {
	// Postgres refuses to compare a UUID column with anything else, which would
	// surface as a 500. No note has such an id.
	if uuid.Validate(id) != nil {
		return model.Note{}, mishap.New("note not found", e.NotFound)
	}
	const q = `SELECT id, title, body, created_at, updated_at FROM notes WHERE id = $1`
	var out model.Note
	if err := a.pg.Get(ctx, &out, q, id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return model.Note{}, mishap.New("note not found", e.NotFound)
		}
		return model.Note{}, mishap.Wrap(err, "get note")
	}
	return out, nil
}
