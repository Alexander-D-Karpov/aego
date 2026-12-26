"""Synthetic evidence exercises the validator only, never the product matrix."""

import base64
import hashlib
import json
from pathlib import Path
import shlex
import shutil
import tempfile
import unittest

import story_acceptance as gate
import story_capture as stress
import story_host
import story_tutorial as tutorial
import story_web


class StoryValidation(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.folder = Path(tmp.name)
        self.revision = {"source_sha": "e" * 40, "tree_id": "f" * 40}
        self.rows = gate.plan(self.revision)
        self.payload = self.folder / "test.log"
        self.payload.write_text("fixture output\n", encoding="utf-8")
        self.sample = self.folder / "skip.json"
        gate.save(self.sample, list(gate.skip_points()))

    def check(self, rows=None):
        gate.validate(self.rows.values() if rows is None else rows, self.revision, self.folder)

    def metrics(self, row):
        tape = gate.TAPE.read_bytes()
        ticks = (6, 28, 54, 74, 90, 108, 126, 146, 166, 336, 400)
        actions = "call reveal call first relayA relayB talk skip option0 skip".split()
        trace = dict(Tape=base64.b64encode(tape).decode(),
                     Commands=[dict(Tick=ticks[i]+2, Order=i+1, Action=a, Key=str(i)) for i,a in enumerate(actions)],
                     Marks=[dict(Tick=n, State=f"{n:064x}") for n in ticks])
        browser = row["platform"] in gate.BROWSERS
        renderer = "Canvas 2D" if row["renderer"] == "canvas2d" else "GL"
        return dict(**row["checks"], TapeHash=hashlib.sha256(tape).hexdigest(), Trace=trace,
                    Renderer="null" if row["tests"] else renderer, Draws=100, Instances=300,
                    Frames=1000, Blocks=100, Peak=0.3 if row["checks"]["Audio"] else 0,
                    OS="js" if browser else "linux", Arch="wasm" if browser else "amd64",
                    browser=row["platform"], version="test", renderer=row["renderer"])

    def crew_metrics(self, row):
        _, lang, route = row["variant"].split("-", 2)
        mask = {"reject": 0, "single-load": 1}.get(route, 3)
        reloads = route in ("single-load", "resume-after")
        browser = row["platform"] in gate.BROWSERS
        end = route in ("open", "skip", "resume-after", "retry", "revisit")
        state = {"seal": "Sealed", "cancel-before": "Opening"}.get(route, "Completed" if end else "Active")
        renderer = "Canvas 2D" if row["renderer"] == "canvas2d" else "GL"
        return dict(Language=lang, Route=route, Joined=True, Handover=route != "reject", Frames=720,
                    Saved=reloads, Restored=reloads, DecisionCount=int(mask == 3), SkippedIntro=route in ("skip", "seal"), RelayMask=mask,
                    VideoFrames=72, State=state, Coins=12 if end else 7, RewardCount=int(end), GateOpen=end,
                    Collision=not end, Transitions=int(end), CartMotion=3 if end else 0, YardReads=2 if route == "retry" else 0,
                    Music=["watch", "alarm", "calm"] if end else ["watch"],
                    Caption="A solar flare knocked out the station’s main grid." if lang == "en"
                    else "Вспышка на Солнце вывела сеть станции из строя.",
                    Renderer="null" if row["tests"] else renderer, Draws=100, Instances=300,
                    OS="js" if browser else "linux", Arch="wasm" if browser else "amd64",
                    browser=row["platform"], version="test", renderer=row["renderer"])

    def make_export(self, root, profile="release"):
        if not root.exists():
            (root / "data").mkdir(parents=True)
            (root / "licenses").mkdir()
            for name in ("last-signal", "data/manifest.aetext", "licenses/SDL3.txt",
                         "data/demo.aepak" if profile == "release" else "data/main.scene"):
                (root / name).write_bytes(b"valid")
            kinds = ["video","videopage","videoposter","sequence","dialogue","audio","uidoc","locales"]
            (root / "export.aetext").write_text(
                f'  module="signal"\n  profile="{profile}"\n  target="linux/amd64"\n  binary="last-signal"\n'
                '    license="licenses/SDL3.txt"\n' + "".join(f'  data "{k}" {{\n' for k in kinds))
            gate.save(root.parent / "source.json", dict(revision=self.revision, target="host",
                                                       files=gate.exported_files(root, "host", profile)))
        return gate.player_inputs(self.revision, root, "host", profile)

    def desktop(self, row, cmd):
        profile = story_web.profile_for(row)
        source = self.make_export(story_web.game_root(self.folder, profile, "host"), profile)
        out = self.folder / ("fixture-"+row["renderer"]+"-"+profile)
        out.mkdir()
        (out/"open.aeinput").write_bytes(story_host.tape())
        (out/"run.log").write_text('gpu vendor=Test renderer="test" version="3.3 (Core Profile)"\n'
            f'video_driver=offscreen audio output rate=44100 channels=2 profile={profile} data=test\n'
            'replaying input from=open.aeinput project=last-signal seed=42')
        gate.save(out/"out.json", dict(Rendered=980, Recording=dict(Done=True, Err=None, Duration=17000000000,
                  Frames=204, Dropped=0, SilentSamples=0, Bytes=3)))
        (out/"movie.mkv").write_bytes(b"mkv")
        files = [gate.evidence(self.folder, out/name) for name in story_host.FILES]
        views = [dict(peak=800, operator=900 if i == 3 else 0, sun=300 if i == 6 else 0,
                      door=2100 if i == 9 else 0, call=1300 if i == 15 else 0) for i in range(17)]
        data = dict(views=views, frames=204, samples=749700, rate=44100, bytes=3,
                    pts_error_ns=0, sha256=files[-1]["sha256"])
        manifest = out / "capture.json"
        gate.save(manifest, dict(revision=self.revision, command=cmd, artifacts=files,
                                 profile=profile, source=source, data=data))
        files.insert(0, gate.evidence(self.folder, manifest))
        return story_host.verify(row, self.revision, self.folder, source, files, cmd, gate.load_json), files

    def test_desktop_requires_voice_film_door_and_yard_in_order(self):
        row = next(r for r in self.rows.values() if r["id"] == "S15-H10" and story_host.selected(r))
        self.protocol(row)
        self.check()
        out = self.folder / "fixture-native-release"
        capture = gate.load_json(out/"capture.json")
        data = capture["data"]
        for i,k in ((3,"operator"),(6,"sun"),(6,"peak"),(9,"door"),(15,"call")):
            view = data["views"][i]
            old, view[k] = view[k], 0
            with self.assertRaisesRegex(ValueError, "missing voiced"):
                story_host.summarize("native", "release", [], (out/"run.log").read_text(),
                                     gate.load_json(out/"out.json"), data)
            view[k] = old
        (out/"movie.mkv").write_bytes(b"bad")
        with self.assertRaises(ValueError):
            self.check()

    def test_export_change(self):
        root = self.folder / "release"
        self.make_export(root)
        with self.assertRaises(ValueError):
            gate.player_inputs(self.revision, root, "web")
        (root / "data/demo.aepak").write_bytes(b"wrong")
        with self.assertRaisesRegex(ValueError, "export changed"):
            gate.player_inputs(self.revision, root, "host")

    def test_crew_requires_actual_results(self):
        row = self.rows["S15-J02/coop-ru-open/chromium/webgl2"]
        metrics = self.crew_metrics(row)
        gate.check_crew(row, metrics)
        for field, value in dict(Language="en", Route="seal", Joined=False, Handover=False, DecisionCount=2,
                                 VideoFrames=1, Caption="other", Music=["watch", "calm"], State="Active",
                                 Collision=True, Coins=7, RewardCount=2, CartMotion=0, Transitions=2).items():
            with self.subTest(field=field), self.assertRaises(ValueError):
                gate.check_crew(row, {**metrics, field:value})

    def clock_files(self, row, cmd):
        prefix = gate.key(row).replace("/", "_")
        data = self.folder / (prefix + ".mkv")
        data.write_bytes(b"unit test placeholder")
        sha = gate.digest(data)
        web = row["platform"] in gate.BROWSERS
        os_name, arch = ("js", "wasm") if web else row["platform"].split("-")
        result = dict(Frames=300, Samples=480000, Uploads=12, Seeks=12, DurationNS=10**10, LastPTS=9966666667,
                      Pulses=[48000,240000,432000], SHA256=sha, Go="go1.fixture", OS=os_name, Arch=arch,
                      Renderer="Canvas 2D" if row["renderer"] == "canvas2d" else "GL", Instances=5, Draws=7,
                      browser=row["platform"], version="test", renderer=row["renderer"])
        decode = dict(sha256=sha, frames=300, stereo_frames=480000, pulses=result["Pulses"], first_pts=0,
                      last_pts=9966666667, last_audio_pts=9966666666, drift_ns=1, max_pts_error_ns="2/3",
                      padding=0, time_base="1/1000000000", video="mjpeg", audio="pcm_s16le", pixel_format="yuvj420p",
                      width=160, height=90, sample_rate=48000, channels=2,
                      ffmpeg="ffmpeg version test", ffprobe="ffprobe version test")
        paths = [self.folder / (prefix + ext) for ext in (".player.json", ".ffmpeg.json", ".manifest.json")]
        gate.save(paths[0], result)
        gate.save(paths[1], decode)
        files = [gate.evidence(self.folder, file) for file in (paths[0], data, paths[1])]
        gate.save(paths[2], dict(command=cmd, revision=self.revision, outputs={paths[0].stem: files},
                                 decoder=gate.digest(gate.ROOT / "tools/mediaprobe/verify_capture.py")))
        return gate.movie_summary(row, result, decode, sha), [*files, gate.evidence(self.folder, paths[2])]

    def platform_fixture(self, row):
        platform = row["platform"]
        case = gate.story_platform
        directory = self.folder / platform
        directory.mkdir(exist_ok=True)
        values, _ = self.clock_files(row, "test")
        recording = values["playback"]
        recording.update(Renderer="CPU", Draws=0, Instances=0, Uploads=0)
        binary, index = case.paths(platform)
        name = "a"*64 + ".aepak"
        (directory / "export.aetext").write_text(
            f'  profile="release"\n  module="signal"\n  target="{platform.replace("-", "/")}"\n')
        (directory / "manifest.aetext").write_text(f'  archive="{name}"\n')
        (directory / "clock.mkv").write_bytes(b"unit test placeholder")
        files = {"licenses/" + file: "b"*64 for file in case.LICENSES}
        files.update({binary: "c"*64, index: gate.digest(directory/"manifest.aetext"),
                      "export.aetext": gate.digest(directory/"export.aetext"),
                      index.removesuffix("manifest.aetext") + name: "d"*64})
        locales = [dict(Language=lang, Route="open", Renderer="null", State="Completed", RewardCount=1,
                        Transitions=1, Coins=12, GateOpen=True, Collision=False, Music=["watch", "alarm", "calm"],
                        VideoFrames=3, FramesRead=72, Samples=144000, Caption=lang, Sound=str(i)*64)
                   for i, lang in enumerate(("en", "ru"))]
        gate.save(directory/"execution.json", dict(Recording=recording, Revision=self.revision, Target=platform,
                  LauncherExit=0, OutsideCheckout=True, Files=files, Locales=locales))
        command = "tools/ci/github-cli-smoke.sh + tools/mediaprobe/verify_capture.py " + platform
        gate.save(directory/"verified.json", dict(command=command, decoded=values["decoded"],
                  decoder=gate.digest(gate.ROOT/"tools/mediaprobe/verify_capture.py")))
        return gate.platform_evidence(row, self.revision, self.folder, directory)

    def test_native_playback_requires_matching_logs(self):
        row = self.rows["S15-H10/decode-offline/windows-amd64/native"]
        self.protocol(row)
        self.check()
        directory = self.folder / row["platform"]
        path = directory / "execution.json"
        data = path.read_text()
        movie = directory / "clock.mkv"
        saved = movie.read_bytes()
        movie.unlink()
        source = self.folder / "linux-amd64"
        source.mkdir()
        local = source / "clock.mkv"
        local.write_bytes(b"different recording")
        with self.assertRaisesRegex(ValueError, "incomplete recording"):
            gate.collect_platform(self.rows.values(), self.revision, self.folder, directory)
        local.write_bytes(saved)
        gate.story_platform.validate(self.revision, directory, row["platform"], local)
        movie.write_bytes(saved)
        for wrong in (data.replace("windows-amd64", "linux-amd64"), data.replace("SDL3.txt", "missing"),
                      data.replace("144000", "143999"), data.replace(self.revision["tree_id"], "0"*40)):
            path.write_text(wrong)
            with self.assertRaisesRegex(ValueError, "native media"):
                gate.platform_evidence(row, self.revision, self.folder, directory)

    def test_clock_frames_audio_and_renderer(self):
        row = self.rows["S15-I09/movie-roundtrip/firefox/canvas2d"]
        actual, files = self.clock_files(row, "test")
        report, playback = actual["decoded"], actual["playback"]
        for changes in (dict(padding=1), dict(stereo_frames=480001), dict(pulses=[48000, 240000]),
                        dict(drift_ns=5), dict(last_pts=9966666666), dict(channels=1), dict(sha256="other")):
            with self.subTest(changes=changes), self.assertRaises(ValueError):
                gate.movie_summary(row, playback, {**report, **changes}, playback["SHA256"])
        for changes in (dict(Frames=299), dict(Seeks=0), dict(Uploads=0), dict(Renderer="GL")):
            with self.subTest(changes=changes), self.assertRaises(ValueError):
                gate.movie_summary(row, {**playback, **changes}, report, playback["SHA256"])
        with self.assertRaisesRegex(ValueError, "mixed recording"):
            gate.movie_evidence(row, self.revision, self.folder, files, "different")

    def page_fixture(self, row):
        status = 206 if row["variant"] == "worker-failure" else int(row["variant"].split("-")[1])
        frames = [600,600,2399,0,1200,1800,2000,600,600]
        if status == 200:
            requests = [dict(phase=phase, status=status, at=0, length=10000) for phase in ("disconnect","boot")]
        else:
            requests = [dict(phase=phase, status=status, at=i*100, length=80) for i,phase in enumerate(
                "boot cancel broken seek-0 seek-2 seek-3 seek-4 seek-5 seek-6 seek-7".split())]
            requests[1]["aborted"] = True
            for i in (1,2,-1):
                requests[i]["at"] = requests[3]["at"]
            requests.extend(dict(phase="worker-" + op, at=1200, length=70, status=status) for op in ("broken","retry"))
        return dict(Fallback=26, Recovered=887, WorkerFailure="unexpected end of data", status=status, archive=10000, requests=requests, Go="go1.test", Frames=2400,
                    Seeks=frames, Audio=[2000+n for n in frames], DurationNS=600_000_000_000, Bytes=16000000,
                    Cancelled=status == 206, OS="js", Arch="wasm", Instances=5, Draws=2, version="fixture",
                    browser=row["platform"], renderer=row["renderer"],
                    Renderer="Canvas 2D" if row["renderer"]=="canvas2d" else "GL")

    def test_page_reuse_disconnect_and_sync(self):
        for status in (206,200):
            row = self.rows[f"S15-H08/http-{status}-seek-disconnect/firefox/canvas2d"]
            ok = self.page_fixture(row)
            gate.page_summary(row, ok)
            for field, bad in (("Audio", [2000]*9), ("Frames", 100), ("Cancelled", status != 206),
                               ("requests", ok["requests"][1:]), ("requests", ok["requests"]*2)):
                with self.subTest(field=field,status=status), self.assertRaises(ValueError):
                    gate.page_summary(row, {**ok, field: bad})
            if status == 206:
                for field, value in (("Fallback",887),("Recovered",26),("WorkerFailure","")):
                    with self.assertRaisesRegex(ValueError, "movie worker"):
                        gate.page_summary(row, {**ok, field:value})
                ok["requests"][1]["aborted"] = False
                with self.assertRaises(ValueError):
                    gate.page_summary(row, ok)

    def tab_report(self, row):
        events = []
        for i, kind in enumerate(("recording", "hidden", "visible", "resumed", "captured")):
            events.append(dict(kind=kind, trusted=True, at=i*2500, stats=dict(ticks=10, frames=30+int(i>=3)),
                               audio=dict(running=True), capture=dict(paused=i==1, active=i<4, frames=10, seconds=2)))
        events[-1]["capture"].update(ready=True, audio=True, seconds=5, width=1280, height=720,
                                     reason="", frames=45, bytes=3, missed=1)
        return dict(browser=row["platform"], passed=True, movie=row["platform"]+"-resumed.webm",
                    renderer="Canvas 2D" if row["renderer"]=="canvas2d" else "GL",
                    version="fixture", events=events, measuredFromEvent=1, clampedOnResume=0, activeSecondsWhileHidden=0,
                    decoded=dict(codec="vp8", audio="opus", frames=40, firstPeak=800, lastPeak=700, audioSeconds=5))

    def test_tabs_require_real_events_and_recovered_tracks(self):
        row = dict(platform="chromium", renderer="webgl2")
        raw = self.tab_report(row)
        stress.hidden_summary(row, raw, 3)
        for obj, field, value in ((raw["events"][1], "trusted", False),
                                  (raw["events"][2]["capture"], "frames", 15),
                                  (raw["decoded"], "lastPeak", 0), (raw["decoded"], "audioSeconds", 7.5)):
            old = obj[field]
            obj[field] = value
            with self.subTest(field=field), self.assertRaises(ValueError):
                stress.hidden_summary(row, raw, 3)
            obj[field] = old

    def web_fixture(self, profile="release"):
        game = story_web.game_root(self.folder, profile)
        if not game.exists():
            (game / "data").mkdir(parents=True)
            (game / "licenses").mkdir()
            for file in ("data/files.json","data/manifest.aetext","game.wasm","game.wasm.gz","wasm_exec.js",
                         "index.html","loader.js","audio-mixer.wasm","audio-worker.js","audio-worker-host.js",
                         "licenses/Go.txt", "data/demo.aepak" if profile=="release" else "data/main.scene"):
                (game / file).write_bytes(b"test")
            kinds = ["video","videopage","videoposter","sequence","dialogue","audio","uidoc","locales"]
            (game / "export.aetext").write_text(
                f'  module="signal"\n  profile="{profile}"\n  target="web"\n  binary="game.wasm"\n'
                '    license="licenses/Go.txt"\n' + "".join(f'  data "{k}" {{\n' for k in kinds))
            gate.save(game.parent/"source.json",dict(revision=self.revision,target="web",files=gate.exported_files(game,"web",profile)))
        return game, gate.player_inputs(self.revision, game, "web",profile)

    def tabs(self, row, cmd):
        game, source = self.web_fixture()
        raw = self.tab_report(row)
        directory = self.folder / (row["platform"]+"-"+row["renderer"])
        directory.mkdir()
        movie = directory / raw["movie"]
        movie.write_bytes(b"tab")
        raw["movieHash"] = gate.digest(movie)
        hashes = {name:gate.digest(game/name) for name in ("game.wasm", "data/manifest.aetext")}
        raw["served"] = hashes
        data, manifest = directory / "results.json", directory / "manifest.json"
        gate.save(data, dict(project="examples/last-signal",digests=hashes,browsers=[raw]))
        gate.save(manifest, dict(command=cmd, revision=self.revision, source=source, results=gate.evidence(self.folder,data),
                                 renderer=row["renderer"], runner=gate.digest(stress.VISIBILITY.with_suffix(".mjs")),
                                 decoder=gate.digest(stress.VISIBILITY.with_name("recording.mjs"))))
        files = [gate.evidence(self.folder, item) for item in (manifest,data,movie)]
        return stress.hidden_summary(row,raw,3), files

    def stress_report(self, cmd):
        source = self.make_export(self.folder / "last-signal/host/release")
        status = dict(Done=True, Err=None, Duration=60*10**9, Frames=1800, Dropped=0, Bytes=20,
                      Peak=4, Queued=0, SilentSamples=0, MaxReadback=5, TotalReadback=7500,
                      MaxEncode=6, TotalEncode=9000)
        base = dict(exit=0, peakKiB=3000, frames=3600, elapsed=60, fps=60, args=[], status=None)
        measured = [dict(base, args=["--record", "watch.mkv", "--record-seconds","60","--record-fps","30"],
                         status=status), dict(bytes=20, missed=0, frames=1800),
                    dict(rate=44100, samples=2646000, peak=15000), base,
                    dict(base, args=["--record-no-audio"]), dict(seconds=2), dict(base, args=["--record","still.png"])]
        folder = self.folder / "stress"
        folder.mkdir()
        outputs = []
        for name in ("watch.mkv", "offline.mkv", "silent.mkv", "still.png"):
            file = folder / name
            file.write_bytes(b"x"*20)
            outputs.append(gate.evidence(self.folder, file))
        packets = [dict(frames=1800, pts_error_ns=0, sha256=outputs[0]["sha256"], bytes=20, samples=2646000, rate=44100),
                   dict(frames=1800, pts_error_ns=0, sha256=outputs[1]["sha256"], samples=2880000, counter=1800, pulses=60)]
        return dict(revision=self.revision, source=source, command=cmd, outputs=outputs, packets=packets,
                    measurements=measured, machine="fixture", driver="test", versions="synthetic",
                    runner=gate.digest(stress.PLAYER), generator=gate.digest(stress.OFFLINE),
                    offline=dict(Frames=1800, Total=1800, Samples=2880000, MaxDraw=1000, Draw=2000, Elapsed=3000))

    def test_stress_rejects_lost_frames_audio_clock_and_stale_export(self):
        data = self.stress_report("test")
        args = self.revision, data["source"], "test", data["outputs"]
        stress.validate_capture(data, *args)
        for target, field, bad in ((data["offline"], "Frames", 1799), (data["packets"][1], "pulses", 59),
                                   (data["packets"][0], "pts_error_ns", 1), (data["measurements"][3], "frames", 3599),
                                   (data["measurements"][0]["status"], "TotalEncode", 0), (data, "source", {})):
            old = target[field]
            target[field] = bad
            with self.subTest(field=field), self.assertRaises(ValueError):
                stress.validate_capture(data, *args)
            target[field] = old

    def film_report(self, row):
        name = stress.film_id(row)
        status = dict(ready=True,active=False,audio=True,reason="",bytes=4,width=1280,height=720,missed=3,seconds=7)
        mix = dict(frames=110,audio="opus",audioSeconds=7,peak=350,codec="vp8")
        film = dict(status=status,decoded=mix,lit=dict(index=40,title=54,sun=380,windows=52),
                    dark=dict(index=92,title=55,sun=376,windows=0))
        return dict(controls=dict(recording=name,icons=8,stats=status,details=mix,
                                  videoOnly=dict(frames=19),mutedMix=dict(mix,peak=0)),
                    report=dict(id=name,film=film,renderer="canvas" if row["renderer"]=="canvas2d" else "webgl2",
                                version="fixture",release=True,scenario="last-signal"))

    def test_films_reject_bad_tracks_or_missing_station(self):
        row = next(r for r in self.rows.values() if r["variant"] == "bus-and-hud")
        for field, change in (("mutedMix",dict(peak=55)), ("videoOnly",dict(audio="opus")),
                              ("lit",dict(windows=2)), ("dark",dict(windows=80)), ("dark",dict(title=0)),
                              ("decoded",dict(audioSeconds=4)), ("decoded",dict(peak=0))):
            raw = self.film_report(row)
            location = raw["controls"] if field in raw["controls"] else raw["report"]["film"]
            location[field].update(change)
            with self.assertRaises(ValueError):
                stress.film_summary(row, raw, 4, 4)

    def films(self, row, cmd):
        game, source = self.web_fixture()
        name = stress.film_id(row)
        directory = self.folder / ("films-"+name)
        directory.mkdir()
        raw = self.film_report(row)
        outputs = [directory/(name+suffix) for suffix in stress.OUTPUTS]
        for file in outputs:
            file.write_bytes(b"film")
        raw.update(files={f.name:gate.digest(f) for f in outputs}, game=gate.digest(game/"game.wasm"))
        manifest, result = directory/"manifest.json", directory/(name+".json")
        gate.save(manifest, stress.film_inputs(self.revision,source,cmd))
        gate.save(result, raw)
        files = [gate.evidence(self.folder,f) for f in (manifest,result,*outputs)]
        return stress.film_summary(row,raw,4,4), files

    def recovery(self, row, cmd):
        profile = story_web.profile_for(row)
        game, source = self.web_fixture(profile)
        wasm = gate.digest(game/"game.wasm")
        files = []
        directory = self.folder / gate.key(row).replace("/", "-")
        directory.mkdir()
        for name in story_web.downloads(row):
            path = directory / name
            if name.endswith(".json"):
                silent = name.endswith("-noaudio.json")
                data = dict(id=path.stem,scenario="last-signal",renderer="canvas" if "canvas" in name else "webgl2",
                            silent=silent,initial=dict(activated=False),external=[],observedFrames=15,
                            release=profile=="release",wasm=wasm,version="fixture",initialBytes=100,voice=None,
                            archive=[dict(status=200 if "canvas" in name else 206)],lastLine=199,
                            station=dict(on=156,off=2,seek=156,recovered=210,header=True,caption=93))
                if silent and data["release"] and data["renderer"] == "webgl2":
                    data["archive"] = [dict(status=206, start=4, end=11, size=19, bytes=n) for n in (3, 8)]
                if not silent:
                    data["initial"].update(label="Enable sound",audio=dict(running=False,consumed=0))
                    data.update(unlocked=dict(running=True,muted=False,consumed=123,out=.1,backend="worker"),
                                voice=dict(running=True,consumed=554),resumed=True,contextRestored=True,
                                afterResume=dict(sun=178,title=96),paused=dict(before=352,after=352,audio=False,simulated=True))
                gate.save(path,data)
            else:
                path.write_bytes(b"fixture")
            files.append(gate.evidence(self.folder,path))
        manifest = directory/"manifest.json"
        gate.save(manifest,dict(revision=self.revision,source=source,command=cmd,runner=gate.digest(story_web.RUNNER),
                               profile=profile,outputs={Path(f["path"]).name:f["sha256"] for f in files}))
        files.insert(0,gate.evidence(self.folder,manifest))
        return story_web.verify(row,self.revision,self.folder,source,files,cmd,gate.load_json),files

    def test_recovery_rejects_missing_silent_run_unlocked_boot_and_context_loss(self):
        row = self.rows["S15-H07/autoplay-hidden-recovery/chromium/webgl2"]
        _, files = self.recovery(row,"test")
        game, _ = self.web_fixture()
        runs = [gate.load_json(self.folder / item["path"]) for item in files
                if item["path"].endswith(".json") and not item["path"].endswith("manifest.json")]
        for node,field,value in ((runs[0]["initial"], "activated", True), (runs[0], "contextRestored", False),
                                 (runs[0]["paused"], "after", 353), (runs[1], "silent", False),
                                 (runs[1]["station"], "caption", 0), (runs[0], "external", ["third-party"]),
                                 (runs[1]["archive"][0], "bytes", 8), (runs[1]["archive"][1], "bytes", 5),
                                 (runs[1]["archive"][1], "start", 5)):
            old = node[field]
            node[field] = value
            with self.subTest(field=field), self.assertRaises(ValueError):
                story_web.summarize(row,runs,gate.digest(game/"game.wasm"),["fixture"])
            node[field] = old

    def display(self, row, cmd):
        game, source = self.web_fixture()
        directory = self.folder / "screens" / gate.key(row).replace("/", "-")
        (directory/"output").mkdir(parents=True, exist_ok=True)
        paths = gate.display_files(row, directory/"output")
        m = self.crew_metrics(dict(row, variant="coop-en-open"))
        m.update(Route="display", Displays=[])
        for file, (mode, seat, ratio, rect) in zip(paths[1:], gate.DISPLAYS, strict=True):
            w,h = 645*ratio,387*ratio
            file.write_bytes(b"\x89PNG\r\n\x1a\n"+b"\x00\x00\x00\rIHDR"+w.to_bytes(4,"big")+h.to_bytes(4,"big"))
            m["Displays"].append(dict(Mode=mode,Owner=seat,DPR=ratio,Width=w,Height=h,
                                       Output=dict(zip("XYWH",rect)),ColorError=4.2,Sun=400,Stray=0))
        gate.save(paths[0],m)
        files = [gate.evidence(self.folder,p) for p in paths]
        player = directory/"player.json"
        gate.save(player,dict(**self.revision,command=cmd,binary={"sha256":"0"*64},inputs=source,outputs={gate.key(row):files}))
        return gate.display_summary(row,m), [*files,gate.evidence(self.folder,player)]

    def test_display_rejects_wrong_seat_color_and_neighbor_pixels(self):
        row = self.rows["S15-H03/split-dpr/chromium/webgl2"]
        actual,files = self.display(row,"test")
        self.assertEqual(actual,gate.display_evidence(row,self.revision,self.folder,files,"test"))
        for attr, value in dict(Owner=0,Sun=0,ColorError=13,Stray=1,DPR=1,Height=387).items():
            m = gate.load_json(self.folder/files[0]["path"])
            m["Displays"][1][attr] = value
            with self.subTest(attr=attr), self.assertRaises(ValueError):
                gate.display_summary(row,m)
        with self.assertRaises(ValueError):
            gate.display_evidence(row,self.revision,self.folder,files[1:],"test")

    def tutorial(self, row, cmd):
        original = tutorial.download(self.rows.values(), self.folder)
        out = self.folder/"tutorial"
        for name in tutorial.TRACKED:
            (out/name).parent.mkdir(parents=True, exist_ok=True)
            (out/name).write_text(name)
        main, owner = "d"*32, "1"*32
        gate.save(out/"tutorial.json",dict(main=main,receiver=owner))
        (out/"beacon/project.aego").write_text(f'module="beacon" mainScene=asset("{main}") directTouch=true allowRecording=true')
        (out/"beacon/scenes/main.aescene").write_text(f'node "{owner}" name="Receiver" beacon.radio.Receiver')
        (out/"beacon/assets/airlock.aesequence").write_text('marker { at=123480000 group="openGate" }\n'*2)
        for name, tests in [("viewer", [tutorial.VIEWER]),
                            ("author", [tutorial.BUILD] + [tutorial.BUILD+"/"+s for s in tutorial.ROUTES])]:
            with (out/(name+".jsonl")).open("w") as log:
                for test in tests:
                    pkg, method = test.split(".")
                    for action in ("run","pass"):
                        print(json.dumps(dict(Action=action,Package="go.akarpov.ru/aego/"+pkg,Test=method)),file=log)
        host = story_web.game_root(self.folder,"release","host")
        self.make_export(host)
        game, _ = self.web_fixture()
        players = {}
        for target, source in [("host",host),("web",game)]:
            root = shutil.copytree(source, out/target)
            if target == "host":
                (root/"last-signal").rename(root/"beacon")
            doc = root/"export.aetext"
            doc.write_text(doc.read_text().replace('"signal"','"beacon"').replace('"last-signal"','"beacon"')
                           + f'  startScene=asset("{main}")\n')
            players[target] = dict(files=gate.exported_files(root,target,module="beacon"))
        case = dict(id="S15-H10",variant="release",renderer="native")
        _, entries = self.desktop({**case,"renderer":"test"},shlex.join(story_host.arguments("last-signal")))
        data = gate.load_json(self.folder/entries[0]["path"])["data"]
        for file in entries[1:]:
            src = self.folder/file["path"]
            shutil.copyfile(src,out/"movie"/src.name)
        (out/"movie/open.aeinput").write_bytes(story_host.tape("beacon", owner))
        log = out/"movie/run.log"
        log.write_text(log.read_text().replace("last-signal","beacon"))
        for browser in tutorial.BROWSERS:
            _, entries = self.recovery(dict(id="fixture",**browser),cmd)
            for file in entries[1:]:
                src = self.folder/file["path"]
                shutil.copyfile(src,out/"browser"/src.name)
        files = [gate.evidence(self.folder,out/n) for n in tutorial.TRACKED]
        manifest = out/"manifest.json"
        gate.save(manifest,dict(revision=self.revision,command=cmd,source=gate.evidence(self.folder,original),
                                assets=files,cli="cli",commands=tutorial.commands(out,"cli"),movie=data,
                                runner=gate.digest(story_web.RUNNER),player=story_host.arguments("beacon"),**players))
        files.insert(0,gate.evidence(self.folder,manifest))
        return tutorial.verify(row,original,self.revision,self.folder,files,cmd,gate.load_json,gate.exported_files),files

    def test_tutorial_rejects_unrelated_download_missing_route_and_wrong_actor(self):
        row = next(r for r in self.rows.values() if r["variant"] == "tutorial")
        with self.assertRaisesRegex(ValueError, "downloads first"):
            tutorial.download(self.rows.values(),self.folder)
        self.go("downloads")
        original = tutorial.download(self.rows.values(),self.folder)
        _, files = self.tutorial(row,"test")
        wrong = self.folder/"unrelated.zip"
        wrong.write_text("wrong")
        with self.assertRaisesRegex(ValueError,"mixed lessons"):
            tutorial.verify(row,wrong,self.revision,self.folder,files,"test",gate.load_json,gate.exported_files)
        for name, before, after, reason in [("author.jsonl","/restore","/other","route"),
                                             ("tutorial.json","1"*32,"0"*32,"tutorial changes")]:
            file = self.folder/"tutorial"/name
            text = file.read_text()
            file.write_text(text.replace(before,after))
            with self.assertRaisesRegex(ValueError,reason):
                tutorial.verify(row,original,self.revision,self.folder,files,"test",gate.load_json,gate.exported_files)
            file.write_text(text)

    def protocol(self, row, **changes):
        name = gate.key(row)
        actual = dict(status="PASS", executed=True, observed="verified fixture",
                      environment="synthetic unit test", renderer=row["renderer"],
                      device="fixture only", emulated=False, backend="fixture",
                      browser_version="test", versions="test", container="mkv", profile="mjpeg",
                      dimensions="320x240", time_base="1 ms", measurements="72 frames", **row["checks"])
        payload = self.payload
        if row["id"] == "S15-E10" and row["checks"]:
            m = self.metrics(row)
            actual = gate.replay_summary(row, m)
            payload = self.folder / (name.replace("/", "_") + "-metrics.json")
            gate.save(payload, m)
        if row["id"] == "S15-J02" and row["checks"]:
            m = self.crew_metrics(row)
            actual = gate.crew_summary(row, m)
            payload = self.folder / (name.replace("/", "_") + "-metrics.json")
            gate.save(payload, m)
        cmd = "synthetic fixture"
        files = [gate.evidence(self.folder, payload)]
        if row["variant"] == "split-dpr":
            actual, files = self.display(row,cmd)
        if row["variant"] == "tutorial":
            actual, files = self.tutorial(row, cmd)
        if story_host.selected(row):
            cmd = shlex.join(story_host.arguments("last-signal"))
            actual, files = self.desktop(row, cmd)
        if story_web.selected(row):
            actual, files = self.recovery(row,cmd)
        if row["variant"] == "bus-and-hud":
            actual, files = self.films(row,cmd)
        if row["variant"] == "resize-pause-resume":
            actual, files = self.tabs(row,cmd)
        if row["variant"] == "off-live-offline":
            report = self.stress_report(cmd)
            file = self.folder / "measurements.json"
            gate.save(file, report)
            files = [gate.evidence(self.folder, file), *report["outputs"]]
            actual = stress.validate_capture(report, self.revision, report["source"], cmd, report["outputs"])
        if gate.is_platform(row):
            cmd, actual, files = self.platform_fixture(row)
        elif row["variant"] in ("movie-roundtrip", "ten-second-impulse"):
            actual, files = self.clock_files(row, cmd)
        if row["id"] in ("S15-H08","S15-H09") and row["platform"] in gate.BROWSERS:
            metrics = self.page_fixture(row)
            actual = gate.page_summary(row, metrics)
            file = self.folder / (name.replace("/", "_") + "-page.json")
            manifest = file.with_suffix(".player.json")
            gate.save(file, metrics)
            data = gate.evidence(self.folder, file)
            gate.save(manifest, dict(revision=self.revision, outputs={file.stem: data}, command=cmd,
                                     runner=gate.digest(gate.ROOT / "tools/websmoke/story-pages.mjs"),
                                     generator=gate.digest(gate.ROOT / "tools/mediaprobe/long/main.go")))
            files = [data, gate.evidence(self.folder, manifest)]
        actual.update(changes)
        output = self.folder / (name.replace("/", "_") + ".json")
        if gate.is_platform(row):
            output = self.folder / row["platform"] / output.name
        proof = dict(**self.revision, key=name, actual=actual, command_or_protocol=cmd, artifacts=files)
        gate.save(output, proof)
        row.update(actual=actual, command_or_protocol=cmd, status="PASS",
                   evidence=[gate.evidence(self.folder, output), *proof["artifacts"]])

    def lessons(self, rows):
        root = self.folder / "lessons"
        root.mkdir(exist_ok=True)
        build = dict(commit=self.revision["source_sha"][:8], buildID="a"*64)
        gate.save(root/"docs-build.json", build)
        (root/"story.wasm").write_bytes(b"fixture")
        for row in rows:
            if row["renderer"] != "wasm-canvas":
                continue
            report, *paths = gate.lesson_files(row)
            (root/report).parent.mkdir(parents=True, exist_ok=True)
            for path in paths:
                (root/path).write_text(path.name)
            locale, lesson = row["variant"].split("-", 1)
            other = "ru" if locale == "en" else "en"
            text = {"dialogue": other+"  · opening → open", "line": "studio neutral",
                    "sequence": "reward → Skip 1 → 1 Coins 12", "record": locale+"  · PTS 1.250",
                    "music": "alarm Boundary Граница", "mix": "Outside Снаружи FX -10",
                    "video": other+"  · PTS 1.542"}
            gate.save(root/report, dict(browser=row["platform"], locale=locale, id=lesson,
                version="fixture", baseline="start", reset="start", edited=text[lesson],
                viewport=dict(width=390, height=844) if locale == "ru" else dict(width=1440, height=1000),
                build=build["buildID"], commit=build["commit"], wasm=gate.digest(root/"story.wasm"),
                runner=gate.digest(gate.ROOT/"tools/websmoke/story.mjs"), initialCanvas="a"*64, editedCanvas="b"*64,
                hashes={path.name:gate.digest(root/path) for path in paths}))
        return gate.lesson_evidence(rows, self.folder, root, self.revision)

    def test_lesson_wrong_build_and_no_change(self):
        rows = list(self.rows.values())
        self.lessons(rows)
        root = self.folder / "lessons"
        report = root / "firefox/ru/dialogue.json"
        data = gate.load_json(report)
        for changes in [dict(commit="c"*8),dict(wasm="d"*64),dict(browser="chromium"),
                        dict(reset="wrong"),dict(edited="unrelated"),dict(editedCanvas=data["initialCanvas"])]:
            gate.save(report, {**data, **changes})
            with self.subTest(changes=changes), self.assertRaises(ValueError):
                gate.lesson_evidence(rows, self.folder, root, self.revision)

    def go(self, mode="headless", *, skip=False, omit=False):
        selected = [r for r in self.rows.values() if gate.run_mode(r) == mode]
        tests = {test for row in selected for test in row["tests"]}
        replay = {gate.replay_child(row): self.metrics(row) for row in gate.replay_rows(selected)}
        crew = {next(t for t in r["tests"] if t.startswith(gate.CREW_TEST + "/")): self.crew_metrics(r)
                for r in gate.crew_rows(selected)}
        tape = self.folder / (mode + "-airlock.json")
        if replay:
            gate.save(tape, next(iter(replay.values()))["Trace"])
        log = self.folder / (mode + ".jsonl")
        packages = set()
        with log.open("w", encoding="utf-8") as f:
            for test in sorted(tests):
                pkg, name = test.split(".Test")
                packages.add(pkg)
                if test == gate.MEDIA_TEST:
                    lines = [f"media segment={i} locale={i%2} seek_ns=34000 max_drift_ns={i} heap=99999 ahead=4192"
                             for i in range(20)]
                    lines.append("audio_frames=28800000 peak_voices=3 max_lead_samples=4192 peak_image=57600 "
                                 "ready=1 in_flight=1 peak_heap=99999 drift_ns=19")
                    for line in lines:
                        print(json.dumps(dict(Package=pkg, Action="output", Test="Test"+name, Output=line+"\n")), file=f)
                if test in crew:
                    line = "test.go:2: crew " + json.dumps(crew[test]) + "\n"
                    print(json.dumps(dict(Package=pkg, Action="output", Test="Test"+name, Output=line)), file=f)
                if test in replay:
                    replay[test]["Trace"]["Tape"] = None
                    line = "test.go:2: replay " + json.dumps(replay[test]) + "\n"
                    for part in (line[:200], line[200:]):
                        print(json.dumps(dict(Package=pkg, Action="output", Test="Test"+name, Output=part)), file=f)
                for action in ("run", "pass"):
                    if action == "pass" and skip:
                        print(json.dumps(dict(Package=pkg, Action="skip", Test="Test"+name+"/skipped")), file=f)
                    print(json.dumps(dict(Package=pkg, Action=action, Test="Test"+name)), file=f)
            for pkg in packages:
                print(json.dumps(dict(Package=pkg, Action="pass")), file=f)
        samples = [gate.evidence(self.folder, self.sample)] if gate.SKIP_TEST in tests and not omit else []
        if replay:
            samples.append(gate.evidence(self.folder, tape))
        manifest = self.folder / (mode + ".json")
        proof = dict(revision=self.revision, mode=mode, log=gate.evidence(self.folder, log),
                     samples=samples, command="go test -json" + (" -race" if mode == "race" else ""), exit=0)
        gate.save(manifest, proof)
        if gate.MIX_TEST in tests:
            self.mixer()
        lessons = self.lessons(selected) if mode == "downloads" else {}
        for row in selected:
            actual = dict(executed=True, status="PASS", tests=row["tests"])
            extra = []
            if gate.MIX_TEST in row["tests"]:
                actual["mixer"], extra = gate.mixer_evidence(self.folder, self.folder)
            if gate.MEDIA_TEST in row["tests"]:
                actual["media"], extra = gate.media_evidence(self.folder, log, write=True)
            if gate.key(row) in lessons:
                actual["lesson"], extra = lessons[gate.key(row)]
            row.update(status="PASS", command_or_protocol=proof["command"], actual=actual,
                       evidence=[gate.evidence(self.folder, manifest), proof["log"], *samples, *extra])

    def mixer(self):
        trial = dict(Blocks=list(range(600, 0, -1)), PeakHeap=24000, FramesRead=600*512, Underruns=0)
        for backend in ("direct", "remote"):
            gate.save(self.folder / f"mix-{backend}.json", dict(Backend=backend, OS="linux", Arch="amd64",
                      Rate=48000, Frames=512, Voices=37, Warmup=120, Dropped=0, EventsLost=0, Allocs=0,
                      BaselineHeap=1000, PreparedHeap=2000, CPUs=4, Threads=2, Go="go1.27.4", Runs=[trial]*3))

    def test_media_segments_and_chart(self):
        self.go("profile")
        self.check()
        log = self.folder / "profile.jsonl"
        text = log.read_text()
        for field in ("segment=7", "locale=1", "max_drift_ns=8", "audio_frames=28800000", "in_flight=1"):
            log.write_text(text.replace(field, field + "99999", 1))
            with self.assertRaisesRegex(ValueError, "media"):
                gate.media_evidence(self.folder, log)
        log.write_text(text)
        (self.folder / "drift.svg").write_text("wrong")
        with self.assertRaisesRegex(ValueError, "drift chart"):
            gate.media_evidence(self.folder, log)

    def test_mixer_observations(self):
        self.go()
        self.check()
        row = next(r for r in self.rows.values() if gate.MIX_TEST in r["tests"] and r["status"] == "PASS")
        run = row["actual"]["mixer"]["remote"]["Runs"][2]
        self.assertEqual((run["p50_ns"], run["p95_ns"], run["p99_ns"]), (300, 570, 594))
        run["max_ns"] = 599
        with self.assertRaisesRegex(ValueError, "metrics differ"):
            self.check()
        path = self.folder / "mix-remote.json"
        good = gate.load_json(path)
        for changes in (dict(Backend="direct"), dict(Voices=36), dict(Allocs=1), dict(Dropped=False),
                        dict(Runs=good["Runs"][:2])):
            gate.save(path, {**good, **changes})
            with self.assertRaises(ValueError):
                gate.mixer_evidence(self.folder, self.folder)
        for change in (dict(Blocks=[1]*599), dict(Blocks=[True]*600), dict(Underruns=1),
                       dict(FramesRead=0), dict(Blocks=[1]*593+[10666667]*7)):
            gate.save(path, {**good, "Runs":[*good["Runs"][:2], {**good["Runs"][2], **change}]})
            with self.assertRaises(ValueError):
                gate.mixer_evidence(self.folder, self.folder)

    def test_replay_requires_same_recording_and_output(self):
        row = self.rows["S15-E10/replay-ru-144-silent/firefox/canvas2d"]
        oracle = self.metrics(row)["Trace"]
        for changes in (dict(Instances=0), dict(Peak=0.3), dict(Blocks=0), dict(Frames=201), dict(Audio=0),
                        dict(TapeHash="0"*64), dict(browser="chromium"), dict(Language="en"),
                        dict(Renderer="OpenGL")):
            with self.subTest(changes=changes), self.assertRaises(ValueError):
                gate.check_replay(row, {**self.metrics(row), **changes}, oracle)
        for track, field, changed in (("Commands", "Tick", 4), ("Commands", "Key", "other"),
                                      ("Marks", "State", "0"*64), ("Marks", "Tick", 12)):
            result = self.metrics(row)
            result["Trace"][track][0][field] = changed
            with self.assertRaisesRegex(ValueError, "diverging"):
                gate.check_replay(row, result, oracle)
        self.go()
        self.check()

    def test_full_fixture(self):
        self.assertEqual(len(gate.IDS), 100)
        for mode in gate.TAGS:
            self.go(mode)
        for row in self.rows.values():
            if not row["tests"]:
                self.protocol(row)
        self.assertTrue(all(r["status"] == "PASS" for r in self.rows.values()))
        self.check()

    def test_routes_require_executed_clients_and_examples(self):
        self.go()
        self.check()
        for name, tests in gate.ROUTES.items():
            code,variant = name
            row = self.rows[f"S15-{code}/{variant}/linux-amd64/none"]
            self.assertEqual(row["status"],"PASS")
            self.assertEqual(row["actual"]["tests"],sorted(tests))
            true_result = row["actual"]
            row["actual"] = dict(true_result, tests=sorted(tests)[1:])
            with self.assertRaises(ValueError):
                self.check()
            row["actual"] = true_result

    def test_inventory_and_identity(self):
        self.check()
        rows = list(self.rows.values())
        for bad in (rows[:-1], rows + [rows[0]], [r for r in rows if r["id"] != "S15-A03"]):
            with self.assertRaises(ValueError):
                self.check(bad)
        for field in ("source_sha", "tree_id", "expected", "base_revision", "initial", "status"):
            with self.subTest(field=field), self.assertRaises(ValueError):
                self.check([{**rows[0], field:"SKIPPED"}, *rows[1:]])

    def test_all_fixed_boundaries_and_negative_controls(self):
        expected = list(gate.skip_points())
        for branch in ("open", "seal"):
            points = [p for p in expected if p["Branch"] == branch]
            self.assertEqual([p["Frame"] for p in points if p["Frame"] >= 0], list(range(481)))
            self.assertEqual(len(points), 499)
            extra = {p["At"] for p in points if p["Frame"] == -1}
            for boundary in (gate.SECOND, 5 * gate.SECOND):
                self.assertTrue({boundary - 1, boundary + 1}.issubset(extra))
        for bad in (expected[1:], expected[:-1]+[expected[0]], [{**expected[0],"Coins": 7}, *expected[1:]],
                    [*expected[:-1], {**expected[-1], "GateOpen": 0}]):
            gate.save(self.sample, bad)
            self.go()
            with self.assertRaisesRegex(ValueError, "skip"):
                self.check()

    def test_missing_sample_file_and_skipped_child(self):
        self.go(omit=True)
        with self.assertRaisesRegex(ValueError, "skip samples"):
            self.check()
        self.go(skip=True)
        with self.assertRaisesRegex(ValueError, "incomplete Go"):
            self.check()

    def test_unexecuted_and_wrong_result(self):
        row = self.rows["S15-J02/coop-en-open/chromium/webgl2"]
        for changes in (dict(status="SKIPPED"), dict(executed=False), dict(observed=" "),
                        dict(observed="SKIP"), dict(coins=7), dict(gate_open=1),
                        dict(renderer="canvas2d"), dict(browser_version=None)):
            self.protocol(row, **changes)
            with self.subTest(changes=changes), self.assertRaises(ValueError):
                self.check()
        self.protocol(row)
        row["actual"] = {}
        with self.assertRaises(ValueError):
            self.check()

    def test_artifacts_and_device(self):
        row = self.rows["S15-J09/touchscreen/linux-amd64/physical"]
        self.protocol(row, emulated=True)
        with self.assertRaisesRegex(ValueError, "physical device"):
            self.check()
        self.protocol(row)
        self.check()
        self.payload.write_bytes(b"other file")
        with self.assertRaisesRegex(ValueError, "evidence changed"):
            self.check()
        self.payload.unlink()
        with self.assertRaisesRegex(ValueError, "missing evidence"):
            self.check()


if __name__ == "__main__":
    unittest.main()
