package project

import (
	"time"

	"github.com/google/uuid"
)

const LogRetentionDays = 30

type Project struct {
	ID          uuid.UUID
	OwnerID     uuid.UUID
	Name        string
	Slug        string
	Description string
	Environment string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}
