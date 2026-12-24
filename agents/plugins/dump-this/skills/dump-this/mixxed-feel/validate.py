#!/usr/bin/env python3
import json
import re
import sys
from pathlib import Path

SCHEMA = Path(__file__).resolve().parent / "schema.json"
UNSAFE = re.compile(r"https?://|<\s*script|javascript:|data:text|\bcurl\b|\beval\(", re.I)


def resolve(schema, root):
    ref = schema.get("$ref")
    if not ref:
        return schema
    node = root
    for part in ref.lstrip("#/").split("/"):
        node = node[part]
    return node


def check(value, schema, root, path, errors):
    schema = resolve(schema, root)
    if "const" in schema and value != schema["const"]:
        errors.append(f"{path}: must be {schema['const']!r}")
        return
    if "enum" in schema and value not in schema["enum"]:
        errors.append(f"{path}: {value!r} is not one of {schema['enum']}")
        return
    kind = schema.get("type")
    if kind == "object":
        if not isinstance(value, dict):
            errors.append(f"{path}: must be an object")
            return
        for key in schema.get("required", []):
            if key not in value:
                errors.append(f"{path}: missing {key}")
        props = schema.get("properties", {})
        for key, item in value.items():
            if key in props:
                check(item, props[key], root, f"{path}.{key}", errors)
            elif schema.get("additionalProperties") is False:
                errors.append(f"{path}: unknown field {key}")
    elif kind == "array":
        if not isinstance(value, list):
            errors.append(f"{path}: must be an array")
            return
        if len(value) < schema.get("minItems", 0) or len(value) > schema.get("maxItems", 10**9):
            errors.append(f"{path}: needs {schema.get('minItems', 0)} to {schema.get('maxItems', '*')} items")
        for i, item in enumerate(value):
            check(item, schema["items"], root, f"{path}[{i}]", errors)
    elif kind == "string":
        if not isinstance(value, str):
            errors.append(f"{path}: must be a string")
            return
        if len(value) < schema.get("minLength", 0) or len(value) > schema.get("maxLength", 10**9):
            errors.append(f"{path}: length outside {schema.get('minLength', 0)}..{schema.get('maxLength', '*')}")
        if "pattern" in schema and not re.search(schema["pattern"], value):
            errors.append(f"{path}: does not match {schema['pattern']}")
    elif kind in ("integer", "number"):
        ok = isinstance(value, int) if kind == "integer" else isinstance(value, (int, float))
        if not ok or isinstance(value, bool):
            errors.append(f"{path}: must be {kind}")
            return
        if "minimum" in schema and value < schema["minimum"]:
            errors.append(f"{path}: below minimum {schema['minimum']}")
        if "maximum" in schema and value > schema["maximum"]:
            errors.append(f"{path}: above maximum {schema['maximum']}")


def strings(node):
    if isinstance(node, str):
        yield node
    elif isinstance(node, dict):
        for item in node.values():
            yield from strings(item)
    elif isinstance(node, list):
        for item in node:
            yield from strings(item)


def semantic(doc, errors):
    inp = doc.get("input", {}) if isinstance(doc, dict) else {}
    style = inp.get("style")
    if style == "mixxed-feel" and "mixxedMode" not in inp:
        errors.append("input: mixxed-feel needs mixxedMode (direct or overlay)")
    if style != "mixxed-feel" and "mixxedMode" in inp and inp["mixxedMode"] != "overlay":
        errors.append("input: mixxedMode direct is only valid for the mixxed-feel style")
    if style == "byos" and "stylePack" not in inp:
        errors.append("input: byos needs stylePack, a Style Pack v1 id")
    if style != "byos" and "stylePack" in inp:
        errors.append("input: stylePack is only valid for the byos style")
    for text in strings(doc):
        if UNSAFE.search(text):
            errors.append(f"text carries a URL or executable-looking content: {text[:40]!r}")
            break


def validate(doc):
    root = json.loads(SCHEMA.read_text(encoding="utf-8"))
    errors = []
    check(doc, root, root, "$", errors)
    semantic(doc, errors)
    return errors


def main():
    default = Path(__file__).resolve().parents[3] / "spec/art-direction/v1/examples"
    targets = [Path(a) for a in sys.argv[1:]] or ([default] if default.is_dir() else [])
    if not targets:
        print("usage: validate.py <contract.json> [...]")
        return 2
    files = []
    for t in targets:
        files += sorted(t.glob("*.json")) if t.is_dir() else [t]
    if not files:
        print("no files to validate")
        return 1
    failed = 0
    docs = []
    for f in files:
        try:
            doc = json.loads(f.read_text(encoding="utf-8"))
        except ValueError as e:
            print(f"{f}: invalid JSON: {e}")
            failed += 1
            continue
        errs = validate(doc)
        docs.append(doc)
        if errs:
            failed += 1
            print(f"{f}: invalid")
            for e in errs:
                print(f"  {e}")
        else:
            print(f"{f}: valid ArtDirection v1 ({doc['id']})")
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
