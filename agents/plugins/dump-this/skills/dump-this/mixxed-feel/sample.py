#!/usr/bin/env python3
import argparse
import hashlib
import json
import random
import re
import sys
from pathlib import Path

LIBRARY = Path(__file__).resolve().parent / "library.json"
RECIPES = ["report", "story", "slides", "dashboard", "doc", "comparison", "changelog", "landing"]
STYLES = ["classic", "refined", "bold", "avant-garde", "mixxed-feel", "byos"]
OVERLAY_AXES = ["texture", "effects", "motion", "rhythm"]
SECTIONS = {
    "report": ["summary", "findings", "evidence", "next-steps"],
    "story": ["opening", "turning-point", "outcome"],
    "slides": ["title", "argument", "close"],
    "dashboard": ["hero", "filters", "list"],
    "doc": ["intro", "body", "reference"],
    "comparison": ["verdict", "options", "tradeoffs"],
    "changelog": ["latest", "history"],
    "landing": ["hero", "proof", "action"],
}


class Refusal(Exception):
    pass


def rng(seed, key):
    return random.Random(int(hashlib.sha256(f"{seed}:{key}".encode()).hexdigest(), 16))


def axes_for(intensity, mode, library):
    order = [a for a in library["axisOrder"] if mode != "overlay" or a in OVERLAY_AXES]
    return order[: min(len(order), 2 + intensity)] if mode != "overlay" else order[: min(len(order), max(2, intensity))]


def sample(args, library):
    emotions = [e for e in (args.primary, args.secondary) if e]
    for e in emotions:
        if e not in library["emotions"]:
            raise Refusal(f"unknown emotion {e!r}; known: {', '.join(sorted(library['emotions']))}")
    if args.recipe not in RECIPES:
        raise Refusal(f"unknown recipe {args.recipe!r}")
    if args.style not in STYLES:
        raise Refusal(f"unknown style {args.style!r}")
    if not 1 <= args.intensity <= 5:
        raise Refusal("intensity must be 1 to 5")
    if not re.fullmatch(r"[A-Za-z0-9_-]{4,64}", args.seed):
        raise Refusal("seed must be 4 to 64 characters of letters, digits, - or _")
    if args.mode == "auto":
        if args.style != "mixxed-feel":
            raise Refusal("an explicit style is respected as chosen; pass --mode overlay to ask for a Mixxed Feel overlay on top of it")
        mode = "direct"
    else:
        mode = args.mode
    if args.style == "mixxed-feel" and mode == "overlay":
        raise Refusal("mixxed-feel as the style is a direct selection; use another style for an overlay")
    if args.style not in ("mixxed-feel",) and mode == "direct":
        raise Refusal("a direct Mixxed Feel needs --style mixxed-feel; an explicit style stays as chosen and only gets an overlay")
    freedom = []
    for axis in axes_for(args.intensity, mode, library):
        pool = []
        for e in emotions:
            for option in library["emotions"][e][axis]:
                if option not in pool:
                    pool.append(option)
        rng(args.seed, axis).shuffle(pool)
        freedom.append({"axis": axis, "range": pool[: max(2, min(len(pool), 2 + args.intensity // 2))]})
    return mode, freedom


def pick(freedom, seed, axis):
    for item in freedom:
        if item["axis"] == axis:
            return rng(seed, "pick:" + axis).choice(item["range"])
    return None


def contract(args, mode, freedom):
    first = lambda axis, fallback: pick(freedom, args.seed, axis) or fallback
    return {
        "schemaVersion": 1,
        "id": args.id,
        "seed": args.seed,
        "input": {
            "intent": args.intent,
            "audience": args.audience,
            "emotions": {"primary": args.primary, **({"secondary": args.secondary} if args.secondary else {})},
            "intensity": args.intensity,
            "recipe": args.recipe,
            "style": args.style,
            **({"mixxedMode": mode} if args.style == "mixxed-feel" or mode == "overlay" else {}),
            **({"stylePack": args.style_pack} if args.style == "byos" else {}),
        },
        "invariants": {
            "content": ["Keep every item and number of the source content"],
            "brand": ["No logo, claim or brand name is invented"],
            "legibility": ["Body text stays at 16px or larger", "Line length stays under 75 characters"],
            "accessibility": ["Visible focus on every control", "State changes are announced to assistive technology"],
        },
        "freedom": freedom,
        "concept": {"statement": args.concept, "signatureElement": args.signature, "derivedFrom": "content"},
        "sections": [{"id": s, "direction": f"Section {s}: apply the picked composition, type and color roles without changing the content."} for s in SECTIONS[args.recipe]],
        "roles": {
            "color": first("color-roles", "Keep the style's own color roles."),
            "type": first("font-pairing", "Keep the style's own type pairing."),
            "rhythm": first("rhythm", "Keep the style's own vertical rhythm."),
            "grid": first("composition", "Keep the style's own grid."),
            "interaction": "Every control works with Enter or Space and shows a visible focus ring.",
            "motion": first("motion", "No motion beyond focus change") + "; removed under reduced motion.",
        },
        "constraints": {"minContrastRatio": 4.5, "reducedMotion": "respect", "keyboard": "required", "minViewportPx": 360, "minTouchPx": 44, "criticBudget": 2},
    }


def main():
    p = argparse.ArgumentParser(description="Sample the degrees of freedom of a Mixxed Feel ArtDirection contract from a seed.")
    p.add_argument("--primary", required=True)
    p.add_argument("--secondary")
    p.add_argument("--intensity", type=int, default=3)
    p.add_argument("--recipe", required=True)
    p.add_argument("--style", default="mixxed-feel")
    p.add_argument("--mode", choices=["auto", "direct", "overlay"], default="auto")
    p.add_argument("--style-pack")
    p.add_argument("--seed", required=True)
    p.add_argument("--id", required=True)
    p.add_argument("--intent", required=True)
    p.add_argument("--audience", required=True)
    p.add_argument("--concept", required=True)
    p.add_argument("--signature", required=True)
    args = p.parse_args()
    try:
        library = json.loads(LIBRARY.read_text(encoding="utf-8"))
        mode, freedom = sample(args, library)
    except Refusal as e:
        print(f"refused: {e}", file=sys.stderr)
        return 2
    json.dump(contract(args, mode, freedom), sys.stdout, indent=2, ensure_ascii=False)
    sys.stdout.write("\n")
    return 0


if __name__ == "__main__":
    sys.exit(main())
