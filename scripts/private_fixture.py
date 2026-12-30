"""Run against a fresh disposable Pagehound server. No existing state accepted."""
import argparse
from contextlib import closing
import hashlib
import json
import os
from pathlib import Path
import socket
import sqlite3
import ssl
import subprocess
import tempfile
import time
from urllib.request import urlopen
from zipfile import ZipFile

ROOT = Path(__file__).resolve().parents[1]


def run(*args, **kwargs):
    return subprocess.run(args, check=True, **kwargs)


def ebook(path, title, text, author="Ada Bell", cover=None):
    cover = cover or run("convert", "-size", "480x720", "xc:#24483e", "-fill", "#d8dea2",
                "-draw", "circle 240,350 385,350", "-fill", "white",
                "-font", ROOT / "assets/res/font/source_serif.ttf", "-gravity", "North",
                "-pointsize", "47", "-annotate", "+0+55", title, "-gravity", "South",
                "-pointsize", "28", "-annotate", "+0+48", author, "jpeg:-",
                stdout=subprocess.PIPE).stdout
    with ZipFile(path, "w") as z:
        z.writestr("mimetype", "application/epub+zip")
        z.writestr("META-INF/container.xml",
                   '<container><rootfiles><rootfile full-path="book.opf"/></rootfiles></container>')
        z.writestr("book.opf", f"""<package xmlns="http://www.idpf.org/2007/opf" version="3.0">
            <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
            <dc:title>{title}</dc:title><dc:creator>{author}</dc:creator><dc:language>en</dc:language>
            </metadata><manifest>
            <item id="cover" href="cover.jpg" media-type="image/jpeg" properties="cover-image"/>
            <item id="story" href="story.xhtml" media-type="application/xhtml+xml"/>
            </manifest><spine><itemref idref="story"/></spine></package>""")
        z.writestr("story.xhtml", f'<html xmlns="http://www.w3.org/1999/xhtml"><body><p>{text}</p></body></html>')
        z.writestr("cover.jpg", cover)


def tls(folder):
    raw = folder / "res/raw"
    raw.mkdir(parents=True)
    ca = raw / "testca.pem"
    run("openssl", "req", "-x509", "-nodes", "-newkey", "rsa:2048", "-keyout", "ca.key",
        "-out", ca, "-days", "1", "-subj", "/CN=LibraryFixture", "-addext",
        "basicConstraints=critical,CA:TRUE", "-addext", "keyUsage=critical,keyCertSign,cRLSign", stderr=subprocess.DEVNULL)
    run("openssl", "req", "-nodes", "-newkey", "rsa:2048", "-keyout", "fixture.key",
        "-out", "fixture.csr", "-subj", "/CN=localhost", stderr=subprocess.DEVNULL)
    Path("test.ext").write_text("subjectAltName=IP:127.0.0.1,IP:10.0.2.2\n"
                                "subjectKeyIdentifier=hash\nauthorityKeyIdentifier=keyid\nextendedKeyUsage=serverAuth\nbasicConstraints=CA:FALSE\n")
    run("openssl", "x509", "-req", "-in", "fixture.csr", "-CA", ca, "-CAkey", "ca.key",
        "-CAserial", "test.srl", "-CAcreateserial", "-out", "fixture.pem", "-days", "1",
        "-extfile", "test.ext")
    return ca


def orchard(folder, shelf):
    def jacket(title, size, color, drawing):
        return run("convert", "-size", size, "xc:" + color, "-draw", drawing,
                   "-fill", "#fff3d6", "-font", ROOT / "assets/res/font/source_serif.ttf",
                   "-gravity", "North", "-pointsize", "56", "-annotate", "+0+34", title,
                   "-gravity", "South", "-pointsize", "31", "-annotate", "+0+32", "Mira Lane",
                   "jpeg:-", stdout=subprocess.PIPE).stdout

    fruit = jacket("The Orchard", "480x720", "#283e34",
                   "fill '#738453' ellipse 187,259 95,51 0,360 fill '#eec479' circle 236,423 359,423 "
                   "fill '#d96839' circle 260,439 371,439 fill '#132f24' polygon 214,245 229,229 273,370 263,377 "
                   "fill '#afbc79' ellipse 337,289 81,34 0,360")
    ebook(folder / "Orchard.epub", "The Orchard", "The last apples ripened in October.", "Mira Lane", fruit)
    sky = jacket("Orchard Road", "480x480", "#7e3e2e",
                 "fill '#e9ae63' circle 246,213 319,213 fill '#283e34' polygon 0,249 480,316 480,480 0,480 "
                 "fill '#536048' polygon 0,371 480,234 480,480 0,480 fill '#d99e64' polygon 210,311 260,311 390,480 48,480")
    (folder / "road.jpg").write_bytes(sky)
    (shelf / "Orchard Road").mkdir()
    run("ffmpeg", "-nostdin", "-loglevel", "error", "-f", "lavfi", "-i",
        "anullsrc=channel_layout=mono:sample_rate=44100", "-i", folder / "road.jpg",
        "-t", "20", "-map", "0:a", "-map", "1:v", "-c:v", "copy", "-id3v2_version", "3",
        "-metadata", "title=Orchard Road", "-metadata", "artist=Mira Lane", "-metadata",
        "album=Orchard Road", "-metadata:s:v", "comment=Cover (front)", shelf / "Orchard Road/01.mp3")


def prepare(folder, command, hold):
    shelf = folder / "household"
    (shelf / "Far Sound").mkdir(parents=True)
    archive = folder / "archive"
    archive.mkdir()
    ebook(shelf / "Return.epub", "Return", "The ferry was empty.")
    ebook(folder / "Far Sound.epub", "Far Sound", "In the dusk, a bell rang twice.")
    ebook(folder / "Second.epub", "Far Sound", "At dusk the bell rang again.")
    ebook(folder / "Lanterns.epub", "Lanterns", "A light flickered on the water.")
    for title, filename in [("Far Sound", shelf / "Far Sound/01.mp3"), ("Return", folder / "Return.mp3")]:
        run("ffmpeg", "-nostdin", "-loglevel", "error", "-f", "lavfi", "-i",
            "anullsrc=channel_layout=mono:sample_rate=44100", "-t", "45", "-metadata",
            "title=" + title, "-metadata", "artist=Ada Bell", "-metadata", "album=" + title,
            "-b:a", "64k", filename)
    if hold:
        orchard(folder, shelf)
    run(*command, "init")
    run(*command, "library-add", "Household", shelf)
    run(*command, "library-add", "Family Classics Archive", archive)
    if hold:
        run(*command, "user-add", "orchard", "--library", "Household", "--download", input=b"synthetic-fixture")
    for name in ["alice", "bob", "solo", "reader", "visitor", "borrower", "former"]:
        grants = [] if name == "solo" else ["--library", "Household"]
        if name in ("reader", "alice"):
            grants.extend(["--library", "Family Classics Archive"])
        run(*command, "user-add", name, "--download", *grants, input=b"synthetic-fixture")
    run(*command, "scan")


def activate(state, private_default):
    with closing(sqlite3.connect(state / "library.sqlite")) as db, db:
        db.execute("UPDATE library_policy SET enabled=1,default_private=? WHERE id=1", (private_default,))
        db.execute("""INSERT INTO user_permissions(user,upload)
                   SELECT id,username IN ('alice','bob','reader','former','orchard') FROM users WHERE active
                   ON CONFLICT(user) DO UPDATE SET upload=excluded.upload""")
        db.execute("""INSERT INTO library_permissions(user,private_upload)
                   SELECT id,username NOT IN ('visitor','former') FROM users WHERE active
                   ON CONFLICT(user) DO UPDATE SET private_upload=excluded.private_upload""")
        db.execute("INSERT INTO palettes(id,name,light,dark,source) VALUES(?,?,?,?,?)",
                   ("autumn", "Autumn", "#fdf2df #351e0b #87460c", "", "Synthetic fixture"))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    parser.add_argument("--hold", action="store_true", help="keep the fixture running for native UI checks")
    parser.add_argument("--private-default", action="store_true", help="exercise a missing Private default")
    args = parser.parse_args()
    binary = args.binary.resolve()
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 29438 if args.hold else 0))
        port = sock.getsockname()[1]
    address = f"127.0.0.1:{port}"
    with binary.open("rb") as handle:
        print("Server SHA-256", hashlib.file_digest(handle, "sha256").hexdigest(), flush=True)
    with tempfile.TemporaryDirectory(prefix="ph-private-") as tmp:
        folder = Path(tmp).resolve()
        os.chdir(folder)
        state = folder / "state"
        state.mkdir(mode=0o700)
        command = [binary, "--state", state]
        prepare(folder, command, args.hold)
        ca = tls(folder)
        trust = ssl.create_default_context(cafile=str(ca))
        with subprocess.Popen([*command, "serve", "--bind", address, "--cert", "fixture.pem",
                               "--key", "fixture.key"]) as process:
            try:
                for _ in range(80):
                    if process.poll() is not None:
                        raise RuntimeError("Fixture exited")
                    try:
                        with urlopen("https://" + address + "/v1/info", context=trust, timeout=3) as response:
                            if json.load(response).get("privateLibrariesV1") is not True:
                                raise RuntimeError("Fixture requires private library support")
                        break
                    except OSError:
                        time.sleep(.2)
                else:
                    raise RuntimeError("Fixture was unavailable")
                activate(state, args.private_default)
                print("Isolated server", address, folder, flush=True)
                run("go", "test", "-count=1", "-run", "^TestPrivateServer$", "-v", "./mobile",
                    cwd=ROOT, env=dict(os.environ, SSL_CERT_FILE=str(ca), PAGEHOUND_PRIVATE_FIXTURE=tmp,
                                       PAGEHOUND_PRIVATE_PORT=str(port), PAGEHOUND_DEFAULT_PRIVATE=str(args.private_default)))
                if args.hold:
                    with closing(sqlite3.connect(state / "library.sqlite")) as db, db:
                        db.execute("""INSERT INTO metadata(item,data,original,revision,updated,source)
                            SELECT i.id,json_object('series',json_array(json_object('id','orchard','name','Orchard County',
                            'sequence',CASE WHEN i.kind='epub' THEN '1' ELSE '2' END))),'{}',1,0,'Manual'
                            FROM items i JOIN private_libraries p ON p.library=i.library
                            JOIN users u ON u.id=p.owner WHERE u.username IN ('orchard', 'reader')
                            AND i.title IN ('The Orchard', 'Orchard Road')
                            ON CONFLICT(item) DO UPDATE SET data=excluded.data,revision=revision+1""")
                    print("Ready for UI tests", folder, flush=True)
                    process.wait()
            finally:
                process.terminate()


if __name__ == "__main__":
    try:
        main()
    except KeyboardInterrupt:
        pass
