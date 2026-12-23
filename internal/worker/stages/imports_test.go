package stages

import (
	"strings"
	"testing"
)

// TC-1761: a file uses a changed one when an import line of it names that
// file in the way of its language, when the package graph says so, and when
// both are of one Go or Java package. A name that is only alike does not
// count.
func TestFilesThatUseAChangedFile(t *testing.T) {
	x := newImports([]string{"app/store.py", "app/reports/__init__.py", "web/src/api.ts", "web/src/cart/index.tsx", "internal/order/store.go", "src/main/java/com/shop/order/OrderService.java",
		"include/codec.h", "src/ledger/mod.rs", "src/util.rs", "README.md"}, map[string][]string{"cmd/api": {"internal/http"}, "internal/http": {"internal/order"}})
	for _, c := range []struct {
		file, lines string
		want        bool
	}{
		{"app/main.py", "import os\nfrom app.store import Store", true},
		{"app/main.py", "from . import store", true},
		{"app/main.py", "from .store import Store as S", true},
		{"app/main.py", "import store", true},
		{"app/main.py", "from app.store import (\n    Store,\n)", true},
		{"app/main.py", "from app.stores import (\n    Store,\n)", false},
		{"app/web/pages.py", "from ..reports import monthly", true},
		{"app/main.py", "from app import reports", true},
		{"tools/main.py", "import store", false},
		{"app/main.py", "from app.stores import Store\nimport app.storefront", false},
		{"app/main.py", "store = 1  # from app.store import x", false},
		{"web/src/App.tsx", "import { get } from './api';", true},
		{"web/src/App.tsx", "import { get } from './api.js';", true},
		{"web/src/pages/Cart.tsx", "const c = require('../cart')", true},
		{"web/src/pages/Cart.tsx", "import c from '@/cart/index'", true},
		{"web/src/App.tsx", "import { get } from 'api';", false},
		{"web/src/App.tsx", "import { get } from './apis';", false},
		{"internal/order/service.go", "", true},
		{"internal/http/routes.go", "", true},
		{"cmd/api/main.go", "", false},
		{"cmd/worker/main.go", "import (\n\t\"fmt\"\n\n\torders \"example.com/shop/internal/order\"\n)", true},
		{"cmd/worker/main.go", "x := []string{\"example.com/shop/internal/order\"}", false},
		{"src/main/java/com/shop/order/Order.java", "", true},
		{"src/main/java/com/shop/web/OrderPage.java", "import com.shop.order.OrderService;", true},
		{"src/main/java/com/shop/web/OrderPage.java", "import com.shop.order.*;", true},
		{"src/main/java/com/shop/web/OrderPage.java", "import static com.shop.order.OrderService.LIMIT;", true},
		{"src/main/java/com/shop/web/OrderPage.java", "import com.shop.order.OrderQuery;", false},
		{"src/main.c", "#include <stdio.h>\n#include \"codec.h\"", true},
		{"src/main.c", "#include \"codecs.h\"", false},
		{"src/main.rs", "mod util;", true},
		{"src/api.rs", "use crate::ledger::{Entry, Ledger};", true},
		{"src/api.rs", "use super::util::trim;", true},
		{"src/api.rs", "use std::util;", false},
		{"notes/guide.md", "from app.store import x", false},
	} {
		if got := x.use(c.file, strings.Split(c.lines, "\n")); got != c.want {
			t.Errorf("%s with %q: %v", c.file, c.lines, got)
		}
	}
}
