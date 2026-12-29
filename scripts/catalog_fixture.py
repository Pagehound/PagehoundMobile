"""Only for the temporary TLS fixture. No existing library paths are accepted."""
import json
import subprocess
import time
from uuid import uuid4


def add_pages(db):
    # Reuse the tiny synthetic EPUB's track manifest for catalog-only tests.
    for i in range(600):
        db.execute("""INSERT INTO items(id,library,digest,active,added,title,author,kind,tracks)
                    SELECT ?,library,?,active,added,?,author,kind,tracks FROM items
                    WHERE kind='epub' AND title='Low Water' LIMIT 1""",
                   (uuid4().hex, uuid4().hex * 2, 'Winter %04d' % i))


def busy_login(db):
    # A real edition change invalidates the cursor even on servers that
    # ignore analysis progress. Stop in time for the manual retry.
    while not db.execute("SELECT 1 FROM logins LIMIT 1").fetchone():
        time.sleep(.02)
    end = time.monotonic() + 7
    while time.monotonic() < end:
        with db:
            db.execute("UPDATE items SET added=added+1 WHERE title='Winter 0000'")
        time.sleep(.02)
    print("Test library is stable again", flush=True)

# Title, byline, colors, series, sequence and subject
WORKS = [
 ('Bracken','June Lane','#20483d','#e3be6e','Salt Coast','2','Mystery'),
 ('Low Water','Vera Orr','#294264','#86c5c2','Salt Coast','10','Mystery'),
 ('The Crossing','Leo Hall','#854739','#fed591','Night ferries','1','Travel'),
 ('Birch Road','June Lane','#4c5679','#e9a695','Salt Coast','1','Fiction'),
 ('Firewatch','Safia Reed','#953f30','#f8b95e','Lookouts','3','Adventure'),
 ('The Estuary','Tom Rivers','#476358','#c9d1a0','Field notes','2.5','Nature'),
 ('Winter Light','Ada Park','#373342','#ddb7ad','Field notes','11','Nature'),
 ('Nightfall','Safia Reed','#263258','#dfb777','Lookouts','2','Adventure'),
 ('Red Atlas','Leo Hall','#873124','#face8b','Night ferries','4','Travel'),
 ('Rushes','Vera Orr','#807140','#f2dfad','Field notes','2','Nature'),
 ('Orchard','June Lane','#6c3643','#ffbb84','Wild fruit','1','Fiction'),
 ('Sea Glass','Ada Park','#235863','#ffd5a0','Salt Coast','3','Mystery'),
 ('Hearth','Tom Rivers','#42324d','#ff9366','Wild fruit','3','Fiction'),
 ('Ice Fields','Vera Orr','#3c556b','#d9eff8','Night ferries','7','Travel'),
 ('Signals','Test Author','#73422f','#e3b767','Lookouts','8','Adventure'),
]

def design(title):
    i = next((j for j,v in enumerate(WORKS) if v[0]==title),0)
    return [
     'circle 240,330 403,330', 'polygon 40,500 240,190 440,500',
     'roundrectangle 72,190 408,550 164,164','polygon 240,158 416,350 240,545 64,350'
    ][i%4]

def portrait(i):
    skin = ['#d9986e','#ae664e','#ebbb94','#995c48'][i%4]
    hair = ['#412d27','#251e1e','#785649','#2d262a'][i%4]
    bg = WORKS[i][3]
    return subprocess.check_output(['convert','-size','300x300','xc:'+bg,
        '-fill', hair,'-draw','ellipse 150,134 94,105 0,360' if i%2 else 'roundrectangle 58,28 242,228 82,82',
        '-fill',WORKS[i][2],'-draw','ellipse 150,313 131,105 0,360',
        '-fill',skin,'-draw','roundrectangle 125,162 175,230 15,15 ellipse 150,132 70,74 0,360',
        '-fill',hair,'-draw','ellipse 104,78 42,22 -30,162 ellipse 185,65 57,25 0,160' if i%3 else 'ellipse 145,64 78,32 0,190',
        '-draw','circle 121,132 126,132 circle 179,132 184,132',
        '-stroke',hair,'-strokewidth','3','-fill','none','-draw',
        'bezier 132,170 148,183 158,179 167,169 '+('circle 120,132 142,132 circle 180,132 202,132 line 143,132 157,132' if i%2 else ''),'jpeg:-'])

def populate(db,items,user):
    now = int(time.time()*1000)
    lib = items[0]['library']
    known = {}
    for index,entry in enumerate(WORKS):
        for b in [x for x in items if x['title']==entry[0]]:
            key = b['id']
            title,author,_,_,series,n,genre = entry
            known.setdefault(title,[]).append(key)
            audio=b['kind']=='audio'
            data=dict(title=title,author=author,contributors=[author],series=[dict(id=series.lower().replace(' ','-'),name=series,sequence=n)],
                      genres=[genre,'Coastal fiction' if not audio else 'Drama'],tags=['shore','tides'],publisher='Tern Press',
                      publishedYear=str(2012+index),isbn='97810000000%02d'%index,language='English',
                      description='A letter found on the last ferry brings a family back to the coast they left behind. A story of old promises, changing tides and a house at the edge of the water.')
            if title == 'Bracken':
                data['description'] = (
                    '<P><I>Bracken</I> begins with a letter left on the last ferry. '
                    'One name on the envelope brings June &amp; her brother back to Salt Coast.</P>'
                    '<p>At low tide they follow a path to a house they thought the sea had taken. '
                    'Inside, the kitchen clock is still running.</p>'
                    '<style>body {color:red}</style>')
            if audio:
                data['narrators']=['Elise Wood']
                data['series'].append(dict(id='on-air',name='On air',sequence=str(index+1)))
            raw=json.dumps(data)
            db.execute('INSERT INTO metadata(item,data,original,revision,updated,source) VALUES(?,?,?,1,?,?) ON CONFLICT(item) DO UPDATE SET data=excluded.data,revision=metadata.revision+1',(key,raw,raw,now,'Synthetic'))
            db.execute('UPDATE items SET added=? WHERE id=?',(now+index*1000,key))
            if title in ('Birch Road','The Crossing','Low Water','Rushes'):
                db.execute('INSERT INTO reading VALUES(?,?,0,1,1,?,?)',(user,key,now-index*60000,int(title=='Rushes')))
    for i,author in enumerate(sorted(set(w[1] for w in WORKS))):
        db.execute('INSERT OR REPLACE INTO profiles VALUES(?,?,?,?,NULL)',(lib,author,author+' writes about island life, vanished footpaths and the towns that grew around the old ferry routes.',portrait(i)))
    for name,titles in [('Summer reading',['Low Water','Red Atlas','Bracken','Birch Road']),('Book club',['Sea Glass','The Crossing','Nightfall']),('Next on audio',['Bracken','Signals']),('To review',[])]:
        key=str(uuid4())
        db.execute('INSERT INTO collections VALUES(?,?,?)',(key,user,name))
        for title in titles:
            for item in known[title]:
                db.execute('INSERT INTO membership VALUES(?,?,?)',(key,item,now))
    key=str(uuid4())
    db.execute('INSERT INTO shelves VALUES(?,?,?,?,?)',(key,lib,'Staff picks','',now))
    for i,title in enumerate(['Firewatch','Bracken','Sea Glass','Rushes','Orchard']):
        for item in known[title]:
            db.execute('INSERT INTO shelf_books VALUES(?,?,?)',(key,item,i))
