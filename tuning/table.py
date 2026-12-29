"""Prints the results of measure.sh as a table: table.py FILE LABEL [LABEL]. With two labels, also the difference in per cent."""
import json
import sys
from statistics import median

SAME = 5  # per cent: less than this is noise between two runs
LONGEST = 40  # letters: longer texts are only in the file


def read(path):
    """{name: {unit, better, values: {label: [value]}}}, in the order in which the tests ran.
    A line that a power cut left in half is ignored."""
    tests = {}
    with open(path, encoding="utf-8", errors="replace") as f:
        for line in f:
            try:
                r = json.loads(line)
            except ValueError:
                continue
            test = tests.setdefault(r["name"], {"unit": "", "better": "", "values": {}})
            if r["unit"]:
                test.update(unit=r["unit"], better=r["better"])
            if r["value"] is not None:
                test["values"].setdefault(r["label"], []).append(r["value"])
    return tests


def value(test, label):
    """The middle one of the numbers, or the last text."""
    values = test["values"].get(label, [])
    numbers = [v for v in values if isinstance(v, (int, float))]
    if numbers:
        return median(numbers)
    return values[-1] if values else None


def show(v, unit):
    if v is None:
        return "not measured"
    text = v if isinstance(v, str) else f"{v:.2f}".rstrip("0").rstrip(".")
    return f"{text} {unit}".strip()


def difference(test, a, b):
    if a is None or b is None:
        return ""
    if isinstance(a, str) or isinstance(b, str) or not a:
        return "same" if a == b else "changed"
    change = (b - a) / a * 100
    if not test["better"]:
        return f"{change:+.0f} %"
    verdict = "same" if abs(change) < SAME else "better" if (change > 0) == (test["better"] == "more") else "worse"
    return f"{change:+.0f} %  {verdict}"


def table(tests, labels):
    compared = len(labels) == 2
    rows = [["Test", *labels] + (["Difference"] if compared else [])]
    for name, test in tests.items():
        values = [value(test, label) for label in labels]
        cells = [show(v, test["unit"]) for v in values]
        if any(v is not None for v in values) and max(map(len, cells)) <= LONGEST:
            rows.append([name, *cells] + ([difference(test, *values)] if compared else []))
    widths = [max(map(len, column)) for column in zip(*rows)]
    rows.insert(1, ["-" * w for w in widths])
    return "\n".join("  ".join(cell.ljust(w) for cell, w in zip(row, widths)).rstrip() for row in rows)


if __name__ == "__main__":
    print(table(read(sys.argv[1]), sys.argv[2:]))
