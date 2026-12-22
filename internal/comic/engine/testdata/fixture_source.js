// Venera-style fixture source for offline engine tests.
class FixtureSource extends ComicSource {
  constructor() {
    super();
    this.key = 'fixture';
    this.name = "Fixture Manga";
    this.version = "1.2.3";
    this.minAppVersion = "0.1.0";
    this.url = 'https://scripts.invalid/other.js';
    this.settings = {
      api: { title: 'API', type: 'text', default: 'https://fixture.invalid' }
    };
    const api = () => this.loadSetting('api') || 'https://fixture.invalid';
    const fetchText = async (url) => {
      const resp = await Network.get(url);
      return await Convert.decodeUtf8(resp.body);
    };
    this.search = {
      optionList: [{ options: ['all-全部', 'new-最新'] }],
      load: async (keyword, options, page) => {
        const html = await fetchText(
          api() + '/search?q=' + encodeURIComponent(keyword) +
          '&page=' + page + '&opt=' + (options && options[0] || '')
        );
        const doc = new HtmlDocument(html);
        const comics = doc.querySelectorAll('li.comic').map((el) => new Comic({
          id: el.attributes['data-id'],
          title: el.querySelector('a.title').text.trim(),
          cover: el.querySelector('img').attributes['src'],
          tags: ['Tag']
        }));
        doc.dispose();
        return { comics, maxPage: 2 };
      }
    };
    this.comic = {
      loadInfo: async (id) => {
        const resp = await fetch(api() + '/detail/' + id);
        const data = await resp.json();
        const chapters = {};
        for (const c of data.chapters) chapters[c.id] = c.title;
        return new ComicDetails({
          title: data.title,
          cover: data.cover,
          chapters: chapters,
          tags: { 作者: ['测试作者'] }
        });
      },
      loadEp: async (id, epId) => {
        const resp = await fetch(api() + '/images/' + id + '/' + epId);
        return await resp.json();
      },
      onImageLoad: async (image) => {
        return { headers: { Referer: 'https://fixture.invalid/' } };
      }
    };
    this.explore = [{
      title: '热门',
      load: async (page) => {
        const html = await fetchText(api() + '/explore?page=' + page);
        const doc = new HtmlDocument(html);
        const comics = doc.querySelectorAll('li.comic').map((el) => new Comic({
          id: el.attributes['data-id'],
          title: el.querySelector('a.title').text.trim()
        }));
        doc.dispose();
        return { comics };
      }
    }];
  }
}
source = new FixtureSource();
ComicSource.sources[source.key] = source;
UI.showMessage('fixture ready');
console.log('fixture loaded');
