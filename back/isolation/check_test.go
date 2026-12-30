package isolation

import (
	"net/http"
	"os"
	"strings"
	"testing"

	"aphel/config"
	"aphel/core"
	"aphel/database"
	"aphel/database/databasetest"
	"aphel/module"
	"aphel/server"
	"aphel/tenancy"
)

func TestTwoTenantsOfOneInstallationShareNothing(t *testing.T) {
	t.Chdir(t.TempDir())
	db := databasetest.Open(t)
	app, err := module.NewApp(core.Module, module.Module{Key: "letters"})
	if err != nil {
		t.Fatal(err)
	}
	address := strings.TrimSuffix(os.Getenv(databasetest.Variable), "/") + "/" + db.Name()
	control, err := tenancy.Connect(t.Context(), config.Control{DatabaseURL: address, TenantConnections: 4}, app)
	if err != nil {
		t.Fatal(err)
	}
	defer control.Close()
	if err := control.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	directory, err := tenancy.Load(t.Context(), control)
	if err != nil {
		t.Fatal(err)
	}
	outcomes, err := Check(t.Context(), control, &tenancy.Dispatcher{
		Directory: directory, Runtimes: tenancy.NewRuntimes(control), App: (&server.Server{App: app}).Handler(), Health: http.HandlerFunc(server.Health),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(outcomes) != 10 {
		t.Errorf("%d outcomes", len(outcomes))
	}
	for _, outcome := range outcomes {
		if !outcome.Passed || strings.HasPrefix(outcome.Detail, "skipped") {
			t.Errorf("%s: %s", outcome.Name, outcome.Detail)
		}
	}
	left, err := database.All(t.Context(), db, database.Value[string], "SELECT schema_name FROM information_schema.schemata WHERE LEFT(schema_name, ?) = ?", len(db.Name())+1, db.Name()+"_")
	if err != nil || len(left) != 0 {
		t.Errorf("left the databases %v, %v", left, err)
	}
}
