package wire

import (
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

func Connect() {
	said.UseWords(views.Say)
}
