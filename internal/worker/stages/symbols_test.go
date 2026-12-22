package stages

import (
	"strings"
	"testing"
)

// TC-1718: the declaration a place stands in, by which two problems of one
// file are told apart when the lines move.
func TestEnclosingDeclaration(t *testing.T) {
	for _, c := range []struct {
		name, file, text string
		start, end       int
		want             string
	}{
		{"python body", "a.py", "class Books:\n    def create(self, x):\n        # note\n        if x:\n            return 1\n", 5, 5, "Books.create"},
		{"python decorator", "a.py", "@router.delete(\n    \"/books\",\n)\nasync def delete_book(id):\n    pass\n", 1, 5, "delete_book"},
		{"python declaration", "a.py", "def a():\n    pass\n\ndef b():\n    pass\n", 4, 5, "b"},
		{"python top level", "a.py", "import os\nLIMIT = 3\n", 2, 2, ""},
		{"python range", "a.py", "LIMIT = 3\ndef a():\n    pass\n", 1, 3, "a"},
		{"go method", "a.go", "package a\n\nfunc (s *Server) Close(\n\tforce bool,\n) error {\n\tif force {\n\t\treturn nil\n\t}\n}\n", 7, 7, "Server.Close"},
		{"go function", "a.go", "func Open(p string) error {\n\treturn nil\n}\n", 2, 2, "Open"},
		{"go type", "a.go", "type Config struct {\n\tName string\n}\n", 2, 2, "Config"},
		{"script callback", "a.ts", "export function useLoans() {\n  useEffect(() => {\n    load();\n  });\n}\n", 3, 3, "useLoans"},
		{"script arrow", "a.tsx", "export const Page = ({ id }: Props) => {\n  return null;\n};\n", 2, 2, "Page"},
		{"script method", "a.js", "class Store {\n  async load(id) {\n    if (id) {\n      return 1;\n    }\n  }\n}\n", 4, 4, "Store.load"},
		{"java method", "A.java", "public class Orders {\n    @Override\n    public List<Order> find(String q) throws IOException {\n        return repo.find(q);\n    }\n}\n", 4, 4, "Orders.find"},
		{"c allman", "a.c", "#include <stdio.h>\n\nstatic int\nread_all(void)\n{\n    return 1;\n}\n\nint main(int argc, char **argv)\n{\n    return read_all();\n}\n", 11, 11, "main"},
		{"c++ qualified", "a.cpp", "void Store::load(int n) {\n    use(n);\n}\n", 2, 2, "Store.load"},
		{"rust method", "a.rs", "impl<T> Cache<T> {\n    pub async fn get(&self) -> T {\n        self.x\n    }\n}\n", 3, 3, "Cache.get"},
		{"no language", "README.md", "# title\n", 1, 1, ""},
		{"outside the file", "a.go", "package a\n", 9, 9, ""},
	} {
		if got := enclosing(c.file, strings.Split(c.text, "\n"), c.start, c.end); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
