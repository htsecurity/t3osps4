"""What several tests share."""
import importlib.machinery
import importlib.util
import os
import pathlib
import shutil
import stat
import sys

REPO = pathlib.Path(__file__).resolve().parent.parent
sys.dont_write_bytecode = True   # the programs have no .py, and their cache would land next to them


def load(path, name):
    """Imports a program of the repository that has no .py in its name."""
    loader = importlib.machinery.SourceFileLoader(name, str(REPO / path))
    module = importlib.util.module_from_spec(importlib.util.spec_from_loader(name, loader))
    loader.exec_module(module)
    return module


def write(path, text, mode=None):
    path = pathlib.Path(path)
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(text)
    if mode:
        path.chmod(mode)
    return path


def fake_command(folder, name, body):
    """A program that takes the place of a real one while a test runs."""
    return write(pathlib.Path(folder) / name, f"#!/bin/sh\n{body}\n", 0o755)


def prepared(source, root, folder, changes=()):
    """Copies a shell program so that it works inside the folder `root`: its line `ROOT=` gets it,
    and the words that it shares with others come from the repository. changes: (old, new) lines."""
    text = (REPO / source).read_text()
    assert "\nROOT=" in text, f"{source} has no ROOT= line"
    before, after = text.split("\nROOT=", 1)
    text = f"{before}\nROOT={root}{after}"
    text = text.replace("\n. /usr/local/lib/ps4-server/", f"\n. {REPO}/server/files/usr/local/lib/ps4-server/")
    for old, new in changes:
        assert old in text, f"{source} does not have {old!r}"
        text = text.replace(old, new)
    return write(pathlib.Path(folder) / pathlib.Path(source).name, text, 0o755)


def missing(*programs):
    return [p for p in programs if not shutil.which(p)]


def mode_of(path):
    return stat.S_IMODE(os.stat(path).st_mode)


def read_words(folder):
    """{file: its word} of a folder in /run. Locks and other empty files do not count."""
    folder = pathlib.Path(folder)
    files = [f for f in folder.iterdir() if f.is_file()] if folder.is_dir() else []
    return {f.name: f.read_text().strip() for f in files if f.stat().st_size}
