"""Run a disposable native v1 server for these tests. Supply a Pagehound server binary."""
import contextlib
import catalog_fixture as rich
import json
import os
from pathlib import Path
import sqlite3
import ssl
import subprocess
import sys
BUSY = "--busy" in sys.argv
RICH = "--library" in sys.argv or BUSY
# Two EPUB files of one book, on servers that compare the text.
COPIES = "--copies" in sys.argv
import tempfile
import time
from urllib.request import Request, urlopen
from uuid import uuid4
from zipfile import ZipFile, ZIP_DEFLATED

ADDRESS = '127.0.0.1:29432'
PASSWORD = 'synthetic-fixture'
BINARY = Path(sys.argv[1]).resolve()


def run(*args, **options):
    return subprocess.run(args, check=True, **options)


def book(folder, title, author, shade, accent, text, name=None):
    # A typography-only test jacket, using Pagehound's bundled type.
    font = Path(__file__).resolve().parents[1] / 'assets/res/font/source_serif.ttf'
    cover = run('convert', '-size', '480x720', 'xc:' + shade, '-fill', accent,
                '-draw', rich.design(title), '-fill', shade,
                '-draw', ["circle 240,400 380,400","polygon 140,505 365,305 365,505","circle 289,350 360,350"][len(title)%3], '-fill', 'white', '-font', font,
                '-gravity', 'North', '-pointsize', '46', '-annotate', '+0+42', title,
                '-gravity', 'South', '-pointsize', '28', '-annotate', '+0+42', author,
                'jpeg:-', stdout=subprocess.PIPE).stdout
    with ZipFile(folder / ((name or title) + '.epub'), 'w') as archive:
        archive.writestr('mimetype', 'application/epub+zip')
        archive.writestr('META-INF/container.xml', '<container><rootfiles><rootfile full-path="shelf.opf"/></rootfiles></container>')
        extra_item = extra_ref = ''
        if title == 'Bracken':
            extra_item = '<item id="next" href="two.xhtml" media-type="application/xhtml+xml"/>'
            extra_ref = '<itemref idref="next"/>'
            paragraphs = ''.join(f'<p>At marker {i}, the path curved towards the cliffs. A small boat waited for the tide to turn.</p>' for i in range(1, 25))
            archive.writestr('two.xhtml', '<html xmlns="http://www.w3.org/1999/xhtml"><body><h1>Low tide</h1>' + paragraphs + '</body></html>', ZIP_DEFLATED)
        archive.writestr('nav.xhtml','<html><nav><a href="one.xhtml">High tide</a><a href="two.xhtml">Low tide</a></nav></html>' if title=='Bracken' else '<html><nav><a href="one.xhtml">The arrival</a></nav></html>')
        archive.writestr('shelf.opf', f'''<package xmlns="http://www.idpf.org/2007/opf" version="3.0">
          <metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>{title}</dc:title>
          <dc:creator>{author}</dc:creator><dc:language>en</dc:language></metadata>
          <manifest><item id="toc" properties="nav" href="nav.xhtml" media-type="application/xhtml+xml"/><item id="chapter" href="one.xhtml" media-type="application/xhtml+xml"/>
          {extra_item}<item id="cover" href="cover.jpg" media-type="image/jpeg" properties="cover-image"/></manifest>
          <spine><itemref idref="chapter"/>{extra_ref}</spine></package>''')
        archive.writestr('one.xhtml', '<html xmlns="http://www.w3.org/1999/xhtml"><body>' + text + '</body></html>', ZIP_DEFLATED)
        archive.writestr('cover.jpg', cover)


def populate(state, ca):
    token = None
    trust = ssl.create_default_context(cafile=str(ca))

    def request(path, data=None):
        req = Request('https://' + ADDRESS + '/v1/' + path,
                      data=None if data is None else json.dumps(data).encode(),
                      headers={'Content-Type': 'application/json'})
        if token:
            req.add_header('Authorization', 'Bearer ' + token)
        with urlopen(req, context=trust, timeout=5) as response:
            return json.load(response)

    for _ in range(40):
        try:
            info = request('info')
            break
        except OSError:
            time.sleep(0.25)
    account = dict(username='reader', password=PASSWORD)
    if info.get('privateLibrariesV1'):
        account['capabilities'] = ['privateLibrariesV1']
    session = request('session', account)
    token = session['accessToken']
    try:
        for _ in range(90):
            items = request('catalog')['items']
            audio = next(b for b in items if b['kind'] == 'audio' and b['title'] == 'Bracken')
            ebook = next(b for b in items if b['kind'] == 'epub' and b['title'] == 'Bracken')
            # Older servers omit the waveform. Newer ones measure it shortly after starting.
            if 'textProfile' in ebook and audio.get('waveform', True):
                break
            time.sleep(1)
        common = dict(item=ebook['id'], generation=ebook['generation'], otherGeneration=audio['generation'])
        if not ebook['pair']:
            join = dict(common, kind='join', id=str(uuid4()), base=ebook['pairRevision'],
                        other=audio['id'], otherBase=audio['pairRevision'])
            if info.get('privateLibrariesV1'):
                join.update(audienceRevision=ebook['audienceRevision'], otherAudienceRevision=audio['audienceRevision'])
            request('change', join)
        ebook = request('items/' + ebook['id'])
        if COPIES:
            join_tower(request)
        job = str(uuid4())
        with contextlib.closing(sqlite3.connect(state / 'library.sqlite')) as db, db:
            if RICH:
                rich.populate(db,items,session['userId'])
            if BUSY:
                rich.add_pages(db)
            db.execute("INSERT INTO palettes(id,name,light,dark,source) VALUES(?,?,?,?,?)",
                       ('autumn', 'Autumn', '#fdf2df #351e0b #87460c', '', 'Synthetic fixture'))
            db.execute("""INSERT INTO work(id,owner,item,ebook,kind,state,bitrate,channels,updated,progress)
                           VALUES(?,?,?,?,'align','ready',0,0,?,100)""",
                       (job,session['userId'],audio['id'],ebook['id'],int(time.time()*1000)))
            db.execute('INSERT INTO native_maps VALUES(?,?,?,?,?)',
                       (job,ebook['generation'],audio['generation'],json.dumps(ebook['textProfile']['spine']),ebook['pairRevision']))
            db.executemany('INSERT INTO native_cues VALUES(?,?,?,0,?)',
                           [(job,i*1000,i,0 if i<2 else 1 if i<9 else 2) for i in range(25)])
            db.executemany('INSERT INTO native_cues VALUES(?,?,?,1,?)',
                           [(job, i*1000, i, 0 if i < 27 else 1) for i in range(25, 32)])
            # Long gap followed by a mapped manual scroll into track two.
            db.executemany('INSERT INTO native_cues VALUES(?,?,?,1,?)',
                           [(job, 39000 + (p-2)*650 + half*325, 27 + (p-1)*18 + half*9, p)
                            for p in range(2, 21) for half in range(2)])
        request('change',dict(common,kind='place',id=str(uuid4()),base=0,otherBase=0,spine=0,
                paragraph=2,pairRevision=ebook['pairRevision'],followRevision=ebook['followRevision'],
                mapId=job,consent=True,anchor=dict(generation=ebook['generation'],version=1,word=9)))
    finally:
        request('logout',{})


# Join the audiobook to one of the files and wait until the server has linked both.
def join_tower(request):
    for _ in range(90):
        tower = [b for b in request('catalog')['items'] if b['title'] == 'The Tall Tower']
        texts = [b for b in tower if b['kind'] == 'epub']
        if len(texts) == 2 and all(b.get('copies') for b in texts):
            break
        time.sleep(1)
    else:
        raise SystemExit('This server does not link copies of a book.')
    audio = next(b for b in tower if b['kind'] == 'audio')
    if not audio['pair']:
        first = min(texts, key=lambda b: b['id'])
        join = dict(kind='join', id=str(uuid4()), item=first['id'], generation=first['generation'], base=first['pairRevision'],
                    other=audio['id'], otherGeneration=audio['generation'], otherBase=audio['pairRevision'])
        if 'audienceRevision' in first:
            join.update(audienceRevision=first['audienceRevision'], otherAudienceRevision=audio['audienceRevision'])
        request('change', join)


def start(folder):
    state, shelf = folder/'state', folder/'shelf'
    recording = shelf/'Bracken'
    recording.mkdir(parents=True)
    book(shelf,'Low Water','Vera Orr','#344364','#e7ba65','<p>At dawn we took the ferry.</p>')
    book(shelf,'The Crossing','Leo Hall','#744136','#d8a092','<p>The path ran north.</p>')
    book(shelf,'Bracken','June Lane','#24483e','#b6d1aa','<h1>High tide</h1><p>In the morning the gate was open.</p>'
         '<p>The sand was still wet and in it we could see the tracks from the house.</p>')
    if RICH:
        for title,author,base,ink,*_ in rich.WORKS[3:-1]:
            book(shelf,title,author,base,ink,'<h1>The arrival</h1><p>When the last ferry left, the wind changed.</p><p>The road wound between two tall hedges.</p>')
    if COPIES:
        # Longer than the shortest text the server compares.
        text = '<h1>The stair</h1>' + ''.join(
            f'<p>On step {i} the keeper stopped, counted the lamps below and wrote the number in a grey book.</p>' for i in range(1, 81))
        book(shelf, 'The Tall Tower', 'Ada Park', '#3b3f63', '#e4c27a', text)
        book(shelf, 'The Tall Tower', 'Ada Park', '#6b2f3a', '#f0d9b5', text, 'The Tall Tower, second file')
    # A soft hum that rises and falls, so Bracken has a waveform to look at. Signals stays silent.
    hum = ('aevalsrc=.4*sin(1130*t)*exp(-2.6*(.5+.5*sin(1.3*t+%s)*cos(.37*t)))*(.55+.45*sin(4.1*t)):s=44100')
    run('ffmpeg','-loglevel','error','-f','lavfi','-i',hum % 0,
        '-t','34','-metadata','title=Bracken','-metadata','artist=June Lane','-metadata','album=Bracken',
        '-b:a','64k',recording/'01.mp3')
    # Keep the second section's 25s cue outside Pagehound's final 15s guard.
    run('ffmpeg', '-loglevel', 'error', '-f', 'lavfi', '-i', hum % 2,
        '-t', '36', '-metadata', 'title=Low tide', '-metadata', 'artist=June Lane', '-metadata', 'album=Bracken',
        '-b:a', '64k', recording/'02.mp3')
    other = shelf/'Signals'
    other.mkdir()
    run('ffmpeg', '-loglevel', 'error', '-f', 'lavfi', '-i', 'anullsrc=channel_layout=mono:sample_rate=44100',
        '-t', '18', '-metadata', 'title=Signals', '-metadata', 'artist=Test Author', '-metadata', 'album=Signals',
        '-b:a', '64k', other/'01.mp3')
    if COPIES:
        # In a library of its own, so a filter can part it from its ebook.
        tower = folder/'annex/The Tall Tower'
        tower.mkdir(parents=True)
        run('ffmpeg', '-loglevel', 'error', '-f', 'lavfi', '-i', hum % 1,
            '-t', '40', '-metadata', 'title=The Tall Tower', '-metadata', 'artist=Ada Park', '-metadata', 'album=The Tall Tower',
            '-b:a', '64k', tower/'01.mp3')
    ph = [BINARY,'--state',state]
    run(*ph,'init')
    run(*ph,'library-add','Shelf',shelf)
    libraries = ['--library', 'Shelf']
    if COPIES:
        run(*ph, 'library-add', 'Annex', folder/'annex')
        libraries += ['--library', 'Annex']
    run(*ph,'user-add','reader',*libraries,'--download',input=PASSWORD.encode())
    run(*ph,'promote-admin','reader')
    run(*ph,'user-add','guest','--library','Shelf',input=PASSWORD.encode())
    if RICH:
        for name in ['requester', 'observer']:
            run(*ph,'user-add',name,'--library','Shelf','--download',input=PASSWORD.encode())
    run(*ph,'scan')
    raw = folder/'res/raw'
    raw.mkdir(parents=True)
    ca = raw/'testca.pem'
    run('openssl','req','-x509','-nodes','-newkey','rsa:2048','-keyout','ca.key','-out',ca,'-days','1',
        '-subj','/CN=PagehoundFixture','-addext','basicConstraints=critical,CA:TRUE',
        '-addext','keyUsage=critical,keyCertSign,cRLSign',stderr=subprocess.DEVNULL)
    run('openssl','req','-nodes','-newkey','rsa:2048','-keyout','fixture.key','-out','fixture.csr',
        '-subj','/CN=localhost',stderr=subprocess.DEVNULL)
    (folder/'test.ext').write_text('subjectAltName=DNS:localhost,IP:127.0.0.1,IP:10.0.2.2\nsubjectKeyIdentifier=hash\nauthorityKeyIdentifier=keyid\nextendedKeyUsage=serverAuth\nbasicConstraints=CA:FALSE\n')
    run('openssl','x509','-req','-in','fixture.csr','-CA',ca,'-CAkey','ca.key','-CAserial','fixture.srl','-CAcreateserial',
        '-out','fixture.pem','-days','1','-extfile','test.ext')
    if os.getenv('PAGEHOUND_TEST_TLS'):
        import shutil
        tls=Path(os.environ['PAGEHOUND_TEST_TLS'])
        for old,new in [('test.crt',ca),('fixture.key','fixture.key'),('fixture.pem','fixture.pem')]:
            shutil.copyfile(tls/old,new)
    with subprocess.Popen([*ph,'serve','--bind',ADDRESS,'--cert','fixture.pem','--key','fixture.key']) as process:
        try:
            populate(state,ca)
            print('Test server ready at https://' + ADDRESS, 'Directory',folder,flush=True)
            if BUSY:
                with contextlib.closing(sqlite3.connect(state / 'library.sqlite')) as db:
                    rich.busy_login(db)
            process.wait()
        finally:
            process.terminate()


with tempfile.TemporaryDirectory(prefix='pagehound-test-') as temporary:
    root = Path(temporary).resolve()
    os.chdir(root)
    try:
        start(root)
    except KeyboardInterrupt:
        pass
