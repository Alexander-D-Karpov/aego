import {execFileSync} from "node:child_process";

export function verifyEditedArchive(file, entry, snapshot) {
    const verify = `
import json, sys, zipfile
with zipfile.ZipFile(sys.argv[1]) as archive:
    files = archive.namelist()
    if len(files) != len(set(files)) or archive.testzip() is not None:
        sys.exit("Duplicate or corrupt project archive entry")
    if archive.read(sys.argv[2]) != sys.stdin.buffer.read():
        sys.exit("Downloaded project differs from the edited scene")
    print(json.dumps(files))
`;
    return JSON.parse(execFileSync("python3", ["-c", verify, file, entry], {input: snapshot, encoding: "utf8"}));
}
