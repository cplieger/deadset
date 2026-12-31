#!/usr/bin/env python3
"""Measure what one deadset run over the current directory costs, for each cell of a
plan.json shard: the processor time and the largest process of the run, the worker and
the go command included. A cell's engine is the language the run analyzes."""

import json
import os
import pathlib
import subprocess
import sys
import time

# A run over TypeScript takes minutes, and the guard asks for twice the time.
REPS = {'go': 3, 'ts': 1}


def run(language: str) -> dict[str, int]:
    """The cost of one run, which must end with a report."""
    command = ['deadset', 'analyze', f'--languages={language}', '--exit-code=off']
    child = subprocess.Popen(command, stdout=subprocess.DEVNULL)
    _, status, used = os.wait4(child.pid, 0)
    child.returncode = os.waitstatus_to_exitcode(status)
    if child.returncode != 0:
        sys.exit(f'{" ".join(command)} ended with {child.returncode}')
    return {
        'cpu_ms': round((used.ru_utime + used.ru_stime) * 1000),
        'rss_mb': round(used.ru_maxrss / 1024),
    }


def main(cells: str, out: str) -> None:
    results: dict[str, object] = {'schema': 1, 'cells': [], 'seconds': []}
    for cell in json.loads(pathlib.Path(cells).read_text()):
        unit = {field: cell[field] for field in ('scenario', 'scale', 'engine', 'width')}
        if unit['engine'] == 'go':
            run('go')  # Fills the go command's build cache, which is not deadset's work.
        start = time.monotonic()
        reps = [run(unit['engine']) for _ in range(REPS[unit['engine']])]
        seconds = round(time.monotonic() - start, 1)
        results['seconds'].append({**unit, 'seconds': seconds})
        results['cells'] += [
            {**unit, 'window': 'run', 'metric': m, 'kind': 'time', 'reps': [r[m] for r in reps]}
            for m in reps[0]
        ]
        print(unit['engine'], seconds, reps, flush=True)
    pathlib.Path(out).write_text(json.dumps(results) + '\n')


main(*sys.argv[1:])
