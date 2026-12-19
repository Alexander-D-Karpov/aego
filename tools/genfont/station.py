"""Rebuild the Signal Station subsets with fontTools 4.69.1 and the pinned Noto faces."""

import hashlib
import sys
from pathlib import Path

import fontTools
from fontTools import subset
from fontTools.ttLib import TTFont

OUT = Path(__file__).resolve().parents[2] / "examples/ui-coop/assets"
CJK = "你好世界，。！？「」『』（）【】中文漢字中国電台信号設定音量言語調整値発射局接続受信番号放送局登録日本語東京駅入力例空白無改行、。こんにちはせかいステーションメニューラジオプレイヤーゲームスタートオプションフランスキャンセル設定戻る選択波長電力電源開閉保存안녕하세요세계한국어방송국설정신호라디오입력테스트시작메뉴취소확인전원뒤로언어이름장치서울"
LATIN = "U+0020-007E,U+00A0-024F,U+0300-036F,U+0400-052F,U+2000-206F,U+20AC,U+2116,U+2190-2193,U+2212,U+25A1,U+FFFD"


def build(path, digest, name, chars):
    if hashlib.sha256(path.read_bytes()).hexdigest() != digest:
        raise ValueError(f"Wrong input checksum for {path}")
    font = TTFont(path, fontNumber=0, recalcTimestamp=False)
    options = subset.Options()
    options.layout_features = ["*"]
    options.name_IDs = ["*"]
    options.name_languages = ["*"]
    cutter = subset.Subsetter(options=options)
    if chars.startswith("U+"):
        cutter.populate(unicodes=subset.parse_unicodes(chars))
    else:
        cutter.populate(text=chars)
    cutter.subset(font)
    names = font["name"]
    copyright_line = names.getDebugName(0)
    for record in list(names.names):
        if record.nameID not in (0, 5, 13, 14):
            names.names.remove(record)
    for key, value in {1: name, 2: "Regular", 3: name + "-1", 4: name + " Regular", 6: name + "-Regular"}.items():
        names.setName(value, key, 3, 1, 1033)
    filename = name + (".otf" if "CFF " in font else ".ttf")
    if "CFF " in font:
        cff = font["CFF "].cff
        cff.fontNames[0] = name + "-Regular"
        top = cff.topDictIndex[0]
        top.FamilyName, top.FullName = name, name + " Regular"
        for i, fd in enumerate(top.FDArray):
            fd.FontName = name + str(i)
    font.save(OUT / filename)
    license_text = (OUT / "NotoSansArabic-Regular.ttf.license.txt").read_text().split("\n", 1)[1]
    (OUT / (filename + ".license.txt")).write_text(copyright_line + "\n" + license_text)


if __name__ == "__main__":
    if fontTools.__version__ != "4.69.1":
        raise RuntimeError("Requires fontTools 4.69.1")
    root = Path(sys.argv[1]) if len(sys.argv) > 1 else Path("/usr/share/fonts")
    build(root / "noto/NotoSans-Regular.ttf", "478c558ea716033cd60c03438f628dfa75694dcf6b5f6d505a2f05fd2b4f3823",
          "StationSans", LATIN)
    build(root / "noto-cjk/NotoSansCJK-Regular.ttc", "b76b0433203017ca80401b2ee0dd69350349871c4b19d504c34dbdd80541690a",
          "StationCJK", CJK)
