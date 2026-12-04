"""An accepted scan finding must still be recorded on the kept SVG when the PNG frame step fails."""
from __future__ import annotations

import json
from pathlib import Path

from plating.cli import main
from plating.render import RenderError


def _spec(output: str) -> dict:
    return {"title": "demo", "width": 40, "height": 4, "padding": 20, "window": False,
            "steps": [{"command": "ip addr", "output": output}]}


def _run(tmp_path, monkeypatch, frame_render_fails: bool):
    original_read_text = Path.read_text

    def fake_render_svg(cast_path, svg_path, **kwargs):
        if kwargs.get("at") is not None and frame_render_fails:
            Path(svg_path).write_text("<svg>partial</svg>")
            raise RenderError("frame step stopped")
        Path(svg_path).write_text("<svg></svg>")
        return Path(svg_path)

    def frame_read(path, *args, **kwargs):
        if not frame_render_fails and path.name == "demo.frame.svg":
            raise OSError("frame unreadable")
        return original_read_text(path, *args, **kwargs)

    def no_png(*args, **kwargs):
        raise AssertionError("png step must not run")

    monkeypatch.setattr("plating.cli.render_svg", fake_render_svg)
    monkeypatch.setattr("plating.cli.render_png", no_png)
    monkeypatch.setattr(Path, "read_text", frame_read)
    spec_path = tmp_path / "spec.json"
    spec_path.write_text(json.dumps(_spec("inet 10.20.30.40/24\n")))
    out = tmp_path / "out"
    out.mkdir()
    code = main(["render", str(spec_path), "--out-dir", str(out), "--png", "100", "--allow-leaks"])
    return code, out


def test_frame_render_failure_keeps_override_record(tmp_path, monkeypatch, capsys):
    code, out = _run(tmp_path, monkeypatch, frame_render_fails=True)
    captured = capsys.readouterr()
    assert code == 1
    assert (out / "demo.svg").exists()
    assert (out / "demo.svg").read_text().count('id="plating-leak-override"') == 1
    assert "leak override allowed" in captured.out
    assert not (out / "demo.frame.svg").exists()


def test_frame_read_failure_keeps_override_record(tmp_path, monkeypatch, capsys):
    code, out = _run(tmp_path, monkeypatch, frame_render_fails=False)
    captured = capsys.readouterr()
    assert code == 1
    assert (out / "demo.svg").exists()
    assert (out / "demo.svg").read_text().count('id="plating-leak-override"') == 1
    assert "leak override allowed" in captured.out
