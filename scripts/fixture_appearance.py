"""Read or change the disposable account via the website's settings form."""
from html.parser import HTMLParser
from http.cookiejar import CookieJar
from pathlib import Path
import ssl
import sys
from urllib.parse import urlencode
from urllib.request import build_opener, HTTPCookieProcessor, HTTPSHandler, Request

ORIGIN = 'https://127.0.0.1:29432'


class Page(HTMLParser):
    def __init__(self, html):
        super().__init__()
        self.view = {}
        self.csrf = None
        self.feed(html)

    def handle_starttag(self, tag, attrs):
        values = dict(attrs)
        if values.get('id') == 'view':
            self.view = values
        if tag == 'input' and values.get('name') == 'csrf':
            self.csrf = values['value']


def main(directory, *choice):
    trust = ssl.create_default_context(cafile=str(Path(directory) / 'res/raw/testca.pem'))
    client = build_opener(HTTPCookieProcessor(CookieJar()), HTTPSHandler(context=trust))

    def page(path, **fields):
        request = Request(ORIGIN + path, headers={'Origin': ORIGIN},
                          data=urlencode(fields).encode() if fields else None)
        with client.open(request, timeout=10) as response:
            return Page(response.read().decode())

    form = page('/')
    assert form.csrf
    page('/web/sign-in', csrf=form.csrf, username='reader', password='synthetic-fixture')
    view = page('/settings').view
    csrf = view['data-csrf']
    try:
        if choice:
            mode, theme, night = choice
            page('/web/settings', page='appearance', csrf=csrf, mode=mode, theme=theme,
                 night=night, appearanceRevision=view['data-appearance-revision'])
            view = page('/settings').view
        state = tuple(view['data-' + key] for key in ('mode', 'theme-id', 'night'))
        if choice:
            assert state == choice
        print('Website appearance', state)
    finally:
        page('/web/sign-out', csrf=csrf)


if __name__ == '__main__':
    main(*sys.argv[1:])
