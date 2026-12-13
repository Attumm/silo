"""Sphinx configuration for Attumm/silo documentation."""

from __future__ import annotations

import os
import pathlib

ROOT = pathlib.Path(__file__).resolve().parent.parent
raw_version = os.environ.get("DOCS_VERSION") or (ROOT / "VERSION").read_text(encoding="utf-8")
release = raw_version.strip().lstrip("v")
version = ".".join(release.split(".")[:2]) if "." in release else release

project = "silo"
copyright = "2019-2026, Melvin Bijman"
author = "Melvin Bijman"

extensions = [
    "myst_parser",
    "sphinx_rtd_theme",
]

myst_enable_extensions = [
    "colon_fence",
    "deflist",
]
myst_heading_anchors = 3

source_suffix = {
    ".md": "markdown",
    ".rst": "restructuredtext",
}
master_doc = "index"
exclude_patterns = ["build", "Thumbs.db", ".DS_Store"]

html_theme = "sphinx_rtd_theme"
html_title = f"silo v{release}"
html_theme_options = {
    "navigation_depth": 3,
    "collapse_navigation": False,
    "sticky_navigation": True,
}
