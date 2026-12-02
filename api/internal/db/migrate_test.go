package db

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestToPgx5URL(t *testing.T) {
	assert.Equal(t, "pgx5://u:p@h/db", toPgx5URL("postgres://u:p@h/db"))
	assert.Equal(t, "pgx5://u:p@h/db", toPgx5URL("postgresql://u:p@h/db"))
	assert.Equal(t, "pgx5://x", toPgx5URL("pgx5://x"))
}
