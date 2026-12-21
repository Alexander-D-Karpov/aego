"""Regenerate the shipped Last Signal radio performances with eSpeak NG 1.52.0."""

import json
import re
from pathlib import Path
import subprocess
import wave


ASSETS = Path(__file__).resolve().parents[2] / "examples/last-signal/assets"
ROLES = [("power", "request"), ("location", "hint"), ("incident", "storm")]


def main():
    data = json.loads((ASSETS / "radio.aeloc").read_text(encoding="utf-8"))
    radio = {e["Name"]: e["Translations"] for e in data["Entries"] if e["Domain"] == "radio"}
    out = ASSETS / "voice"
    out.mkdir(exist_ok=True)
    for line, key in ROLES:
        for language, voice, rate in [("en", "en-us", 151), ("ru", "ru", 164)]:
            text = radio[key][language]["Forms"]["other"]
            text = re.sub(r"\{@(?:pause=\d+|speed=\d+|/?em|normal|instant)\}", "", text)
            if "{@" in text:
                raise ValueError(f"Unsupported speech direction in {key} ({language})")
            text = text.replace(" A и B ", " эй и би ").replace(" A and B ", " ay and bee ")
            takes = [("radio", rate, 62)]
            if line == "power":
                takes.append(("studio", rate - 28, 39))
            for take, speed, pitch in takes:
                path = out / f"{line}.{language}.{take}.wav"
                subprocess.run(
                    ["espeak-ng", "-v", voice, "-s", str(speed), "-p", str(pitch),
                     "-a", "90", "-w", str(path), "--stdin"],
                    input=text.encode("utf-8"), check=True,
                )
                with wave.open(str(path), "rb") as wav:
                    print(path.name, wav.getnframes(), wav.getframerate(), text)


if __name__ == "__main__":
    main()
