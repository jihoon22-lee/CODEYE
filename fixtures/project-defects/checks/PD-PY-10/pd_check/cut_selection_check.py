"""Builds a twelve-line subtitle file, writes the editing document with the project's own converter,
marks two lines (the third and the twelfth) plus the done marker, runs the cutter on an audio input,
and compares the time ranges the cutter takes with the ranges of the marked subtitles."""
import datetime
import os
import sys
import tempfile
from types import SimpleNamespace

sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), "stubs"))
sys.path.insert(0, os.getcwd())

import srt  # noqa: E402
from moviepy import editor  # noqa: E402

from autocut import utils  # noqa: E402
from autocut.cut import Cutter  # noqa: E402


def main():
    work = tempfile.mkdtemp(prefix="cutcheck-")
    subs = [srt.Subtitle(index=i, start=datetime.timedelta(seconds=10 * i), end=datetime.timedelta(seconds=10 * i + 2),
                         content=f"line number {i}") for i in range(1, 13)]
    srt_fn = os.path.join(work, "talk.srt")
    with open(srt_fn, "w", encoding="utf-8") as f:
        f.write(srt.compose(subs))
    media_fn = os.path.join(work, "talk.mp3")
    open(media_fn, "wb").close()

    utils.trans_srt_to_md("utf-8", True, srt_fn, None)
    md_fn = os.path.join(work, "talk.md")
    md = utils.MD(md_fn, "utf-8")
    keep = {3, 12}
    lines = []
    for line in md.lines:
        text = line.rstrip("\n")
        if md.EDIT_DONE_MAKR in text or any(f"[{k}," in text for k in keep):
            text = text.replace("- [ ]", "- [x]", 1)
        lines.append(text)
    md.lines = lines
    md.write()

    args = SimpleNamespace(inputs=[media_fn, srt_fn, md_fn], encoding="utf-8", force=True, bitrate="10m")
    Cutter(args).run()

    want = sorted((10.0 * k, 10.0 * k + 2) for k in keep)
    got = sorted(editor.subclips)
    print("wanted ranges:", want)
    print("taken ranges: ", got)
    if got != want:
        print("WRONG SUBTITLES KEPT: the cut does not match the marked lines")
        return 1
    print("ok: the cut keeps exactly the marked lines")
    return 0


if __name__ == "__main__":
    sys.exit(main())
