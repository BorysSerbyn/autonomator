package wire

import (
	"github.com/BorysSerbyn/autonomator/core/internal/edge/store"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
)

func Connect() {
	engine.UseReaders(store.Readers())
	engine.UseLogWords(views.Worded)
}
