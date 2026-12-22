package lint

import (
	_ "embed"
	"encoding/json"
	"sync"

	"github.com/thingsdb/ThingsLint/internal/schema"
)

//go:embed testdata/builtins.json
var testBuiltinsJSON []byte

var (
	testBuiltinsOnce sync.Once
	testBuiltinsVal  *schema.Builtins
)

func loadTestBuiltins() *schema.Builtins {
	testBuiltinsOnce.Do(func() {
		var ifaces schema.Interfaces
		if err := json.Unmarshal(testBuiltinsJSON, &ifaces); err != nil {
			panic("failed to unmarshal testdata/builtins.json: " + err.Error())
		}
		testBuiltinsVal = ifaces.Builtins
	})
	return testBuiltinsVal
}
