// Copies a substring into a result string that already owns a heap buffer and reports whether the
// result still uses that buffer afterwards (the buffer is released only by the result's destroy).
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "../include/utf.h"
#include "../include/utf/string.h"

static int
check(size_t start, size_t end, const char *want) {
  utf8_string_t source, result;
  utf8_string_init(&source);
  utf8_string_init(&result);

  if (utf8_string_append_literal(&source, (utf8_t *) "the quick brown fox jumps over the lazy dog", -1) != 0) {
    printf("SETUP PROBLEM: append failed\n");
    return 2;
  }
  if (utf8_string_reserve(&result, 256) != 0 || result.data == result.buf) {
    printf("SETUP PROBLEM: reserve did not move the result to the heap\n");
    return 2;
  }
  utf8_t *owned = result.data;

  if (utf8_string_substring_copy(&source, start, end, &result) != 0) {
    printf("SETUP PROBLEM: substring copy failed\n");
    return 2;
  }

  int bad = 0;
  if (result.len != strlen(want) || memcmp(result.data, want, result.len) != 0) {
    printf("content mismatch for [%zu, %zu)\n", start, end);
    bad = 1;
  }
  if (result.data != owned) {
    printf("BUFFER DROPPED: copy of [%zu, %zu) left the result's heap buffer unreferenced\n", start, end);
    bad = 1;
    // free the block the result no longer points to, so the check itself does not leak
    free(owned);
  } else {
    printf("ok: copy of [%zu, %zu) kept the result's buffer\n", start, end);
  }
  utf8_string_destroy(&result);
  utf8_string_destroy(&source);
  return bad;
}

int
main(void) {
  int bad = 0;
  int r = check(4, 9, "quick");
  if (r == 2) return 2;
  bad |= r;
  r = check(0, (size_t) -1, "the quick brown fox jumps over the lazy dog");
  if (r == 2) return 2;
  bad |= r;
  return bad;
}
