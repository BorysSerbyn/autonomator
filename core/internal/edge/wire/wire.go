package wire

import (
	"github.com/BorysSerbyn/autonomator/core/internal/edge/store"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

func Connect() {
	engine.UseReaders(store.Readers())
	said.UseWords(views.Say)
}
