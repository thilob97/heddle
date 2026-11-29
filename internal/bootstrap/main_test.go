package bootstrap

import (
	"os"
	"testing"

	"github.com/thilob97/heddle/internal/envconfig/envtest"
)

func TestMain(m *testing.M) { os.Exit(envtest.Main(m)) }
