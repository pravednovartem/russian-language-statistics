#!/usr/bin/env python3
"""Переносит точные частоты в SQLite и выводит распределение для префикса."""

import argparse
import csv
import shutil
import sqlite3
import subprocess
import sys
import tempfile
from contextlib import closing
from pathlib import Path


ROOT = Path(__file__).resolve().parent
ALPHABET = "абвгдеёжзийклмнопрстуфхцчшщъыьэюя., !?"
MAX_ORDER = 13
BATCH_SIZE = 50_000


def create_schema(db):
    db.executescript(
        """
        CREATE TABLE windows (
            sequence TEXT PRIMARY KEY,
            count INTEGER NOT NULL CHECK (count > 0)
        ) WITHOUT ROWID;

        CREATE TABLE completed_orders (
            order_number INTEGER PRIMARY KEY,
            observations INTEGER NOT NULL
        );
        """
    )
    for order in range(MAX_ORDER + 1):
        db.execute(
            f"""
            CREATE VIEW markov_{order} AS
            WITH counts AS (
                SELECT substr(sequence, 1, {order}) AS context,
                       substr(sequence, {order + 1}, 1) AS symbol,
                       sum(count) AS count
                FROM windows
                WHERE length(sequence) > {order}
                GROUP BY 1, 2
            )
            SELECT context, symbol, count,
                   CAST(count AS REAL) / sum(count) OVER (PARTITION BY context)
                   AS probability
            FROM counts
            """
        )


def import_windows(db, command, index):
    insert = "INSERT INTO windows (sequence, count) VALUES (?, ?)"
    lengths = [0] * (MAX_ORDER + 2)
    batch = []
    with subprocess.Popen(
        [*command, "windows", "-index", str(index)],
        stdout=subprocess.PIPE,
        cwd=ROOT,
        encoding="utf-8",
    ) as process:
        try:
            for line in process.stdout:
                sequence, frequency = line.rstrip("\n").split("\t")
                count = int(frequency)
                lengths[len(sequence)] += count
                batch.append((sequence, count))
                if len(batch) == BATCH_SIZE:
                    db.executemany(insert, batch)
                    batch.clear()
            if process.wait():
                raise RuntimeError("Экспорт окон из индекса завершился ошибкой")
            db.executemany(insert, batch)
        finally:
            if process.poll() is None:
                process.kill()
    return [sum(lengths[order + 1 :]) for order in range(MAX_ORDER + 1)]


def build_database(index, database, program=None):
    index = index.resolve(strict=True)
    database = database.resolve()
    if index == database or (database.exists() and index.samefile(database)):
        raise ValueError("Пути к индексу и базе должны отличаться")
    if program is None:
        if shutil.which("go") is None:
            raise RuntimeError("Нужен Go или путь к собранной программе в --program")
        command = ["go", "run", "."]
    else:
        command = [str(program.resolve(strict=True))]
    result = subprocess.run(
        [*command, "summary", "-index", str(index)],
        cwd=ROOT,
        check=True,
        capture_output=True,
        encoding="utf-8",
    )
    expected = [int(row["observations"]) for row in csv.DictReader(result.stdout.splitlines())]

    with tempfile.NamedTemporaryFile(
        prefix=".markov-", suffix=".db.tmp", dir=database.parent, delete=False
    ) as file:
        temporary = Path(file.name)
    try:
        with closing(sqlite3.connect(temporary)) as db:
            # Private staging file. The published database is replaced only after commit.
            db.execute("PRAGMA journal_mode = OFF")
            db.execute("PRAGMA cache_size = -65536")
            create_schema(db)
            with db:
                observations = import_windows(db, command, index)
                if observations != expected:
                    raise ValueError("Итоги импорта не совпали с индексом")
                db.executemany("INSERT INTO completed_orders VALUES (?, ?)", enumerate(observations))
        temporary.replace(database)
    finally:
        temporary.unlink(missing_ok=True)
    return observations


def query(database, prefix):
    with closing(sqlite3.connect(database.resolve().as_uri() + "?mode=ro", uri=True)) as db:
        rows = db.execute(
            """
            WITH grouped AS (
                SELECT substr(sequence, :position, 1) AS symbol, sum(count) AS count
                FROM windows
                WHERE sequence >= :prefix AND sequence < :upper
                  AND length(sequence) >= :position
                GROUP BY 1
            )
            SELECT :prefix, symbol, count,
                   CAST(count AS REAL) / sum(count) OVER () AS probability
            FROM grouped
            ORDER BY symbol
            """,
            {"position": len(prefix) + 1, "prefix": prefix, "upper": prefix + "\U0010ffff"},
        )
        writer = csv.writer(sys.stdout, lineterminator="\n")
        writer.writerow(("context", "symbol", "count", "probability"))
        writer.writerows(rows)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    build = commands.add_parser("build", help="сохранить частоты в базе SQLite")
    build.add_argument("--index", type=Path, default=Path("frequencies.markov"))
    build.add_argument("--program", type=Path, help="исполняемый файл Go, если уже собран")
    find = commands.add_parser("query", help="прочитать распределение из базы SQLite")
    find.add_argument("--prefix", default="")
    for command in (build, find):
        command.add_argument("--database", type=Path, default=Path("markov.db"))

    args = parser.parse_args()
    try:
        if args.command == "build":
            observations = build_database(args.index, args.database, args.program)
            writer = csv.writer(sys.stdout, lineterminator="\n")
            writer.writerow(("order", "observations"))
            writer.writerows(enumerate(observations))
        else:
            prefix = args.prefix.lower()
            if len(prefix) > MAX_ORDER or set(prefix) - set(ALPHABET):
                parser.error("префикс должен содержать от 0 до 13 символов заданного алфавита")
            query(args.database, prefix)
    except (OSError, sqlite3.Error, subprocess.SubprocessError, ValueError, RuntimeError) as error:
        parser.exit(1, f"{error}\n")


if __name__ == "__main__":
    main()
