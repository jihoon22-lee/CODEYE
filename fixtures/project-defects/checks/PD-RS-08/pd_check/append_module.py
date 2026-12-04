import sys

# Appends the check module (first argument) to the end of a source file of the work copy (second argument).
module, target = sys.argv[1], sys.argv[2]
with open(module, encoding="utf-8") as src:
    text = src.read()
with open(target, "a", encoding="utf-8") as dst:
    dst.write(text)
print("appended", module, "to", target)
