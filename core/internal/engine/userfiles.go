package engine

import "github.com/BorysSerbyn/autonomator/core/internal/userfiles"

var read userfiles.Readers

func UseReaders(r userfiles.Readers) { read = r }
