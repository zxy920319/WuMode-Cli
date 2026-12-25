"""Compute Ticket Rubric v0.3 arithmetic locally. No ticket text is needed."""
import argparse
import json
from decimal import Decimal, ROUND_HALF_UP

WEIGHTS = (15, 10, 15, 20, 20, 10, 10)
VALID = ("0", "1", "2", "3", "4", "5", "U", "NA")


def percent(numerator, denominator):
    if not denominator:
        return None
    value = Decimal(100 * numerator) / denominator
    return float(value.quantize(Decimal("0.01"), rounding=ROUND_HALF_UP))


def calculate(ratings):
    if len(ratings) != 7 or any(r not in VALID for r in ratings):
        raise ValueError("Provide seven ratings from 0..5, U or NA")
    applicable = rated = points = 0
    for weight, rating in zip(WEIGHTS, ratings):
        if rating == "NA":
            continue
        applicable += weight
        if rating != "U":
            rated += weight
            points += weight * int(rating)
    return {
        "rubric": "0.3",
        "ratings": [int(r) if r.isdigit() else r for r in ratings],
        "score": percent(points, 5 * rated),
        "coverage_pct": percent(rated, applicable),
        "rated_weight": rated,
        "applicable_weight": applicable,
    }


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("ratings", nargs=7, choices=VALID, metavar="Q",
                        help="Q1 through Q7, each 0..5, U (unassessed) or NA")
    print(json.dumps(calculate(parser.parse_args().ratings)))

