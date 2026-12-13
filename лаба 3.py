#!/usr/bin/env python3
"""Продолжает русский текст по частотам из лабораторной работы 2."""

import argparse
import subprocess
import sys
from pathlib import Path


LAB = Path(__file__).resolve().parent / "lab2"


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--text", required=True, help="начало текста на русском языке")
    parser.add_argument("--length", type=int, default=250, help="число добавляемых символов")
    parser.add_argument("--order", type=int, default=13, choices=range(14), metavar="0..13")
    parser.add_argument("--seed", type=int, help="фиксирует случайный выбор для повторного запуска")
    parser.add_argument("--index", type=Path, default=Path("frequencies.markov"))
    args = parser.parse_args()
    if args.length < 0:
        parser.error("--length не может быть отрицательным")
    index = args.index.resolve()
    if not index.is_file():
        parser.error(f"Индекс {index} не найден. Запустите сначала python \"лаба 2.py\".")
    command = [
        "go", "run", ".", "generate", "-index", str(index),
        f"-text={args.text}", "-length", str(args.length), "-order", str(args.order),
    ]
    if args.seed is not None:
        command.extend(("-seed", str(args.seed)))
    try:
        return subprocess.run(command, cwd=LAB, check=False).returncode
    except FileNotFoundError:
        parser.exit(1, "Не найдена команда go. Нужен Go 1.22 или новее.\n")


if __name__ == "__main__":
    sys.exit(main())
