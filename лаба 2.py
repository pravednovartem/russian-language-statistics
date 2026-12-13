#!/usr/bin/env python3
"""Подсчёт частот по корпусу и сохранение результата в SQLite."""

import argparse
import subprocess
import sys
from itertools import combinations
from pathlib import Path


LAB = Path(__file__).resolve().parent / "lab2"


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--corpus", type=Path, default=Path("corpus.csv"))
    parser.add_argument("--index", type=Path, default=Path("frequencies.markov"))
    parser.add_argument("--database", type=Path, default=Path("markov.db"))
    args = parser.parse_args()
    corpus, index, database = (path.resolve() for path in (args.corpus, args.index, args.database))

    for first, second in combinations((corpus, index, database), 2):
        if first == second or (first.exists() and second.exists() and first.samefile(second)):
            parser.error("корпус, индекс и база данных должны быть разными файлами")

    try:
        print("Подсчёт частот…", flush=True)
        subprocess.run(
            ["go", "run", ".", "build", "-corpus", str(corpus), "-index", str(index)],
            cwd=LAB,
            stdout=subprocess.DEVNULL,
            check=True,
        )
        print("Запись базы SQLite…", flush=True)
        subprocess.run(
            [sys.executable, str(LAB / "sqlite_export.py"), "build",
             "--index", str(index), "--database", str(database)],
            check=True,
        )
    except FileNotFoundError as error:
        parser.exit(1, f"Не удалось запустить Go или Python: {error}\n")
    except subprocess.CalledProcessError as error:
        parser.exit(error.returncode, "Расчёт завершился с ошибкой.\n")


if __name__ == "__main__":
    main()
