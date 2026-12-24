"""Writes the pairs of the small release, which tests use in place of the big one. Every word here is ours (CC0-1.0); the counts are made up."""
import gzip, hashlib, json, os
os.chdir(os.path.dirname(os.path.abspath(__file__)))
FORMS = dict(
 en='child:children go:goes,going,went,gone buy:buys,buying,bought contract:contracts pay:pays,paying,paid send:sends,sending,sent house:houses,housing,housed be:is,are,was,were,been,am have:has,had,having the a an and we you they it in on for of to not new news:news see:sees,saw,seen saw:saws,sawed good:better,best invoice:invoices meeting meet:meets,met,meeting yesterday tomorrow please can will late die:dies,died,dying color:colours,colors,colour',
 nl='kind:kinderen kopen:koop,koopt,kocht,kochten,gekocht huis:huizen,huisje gaan:ga,gaat,ging,gingen,gegaan betalen:betaal,betaalt,betaalde,betaald factuur:facturen zijn:is,ben,bent,was,waren,geweest hebben:heb,hebt,heeft,had,hadden,gehad de het een en we wij jij je ze in op voor van te niet nieuw:nieuwe meeting gisteren morgen kunnen:kan,kunt,konden laat:late die dat stad:steden sturen:stuur,stuurt,stuurde,gestuurd',
 ru='ребенок:дети,детей,детям идти:иду,идет,шел,шла,шли,идут,идем купить:куплю,купил,купила,купили договор:договоры,договора,договоров платить:плачу,платил,платили дом:дома,дому,домов быть:был,была,были,есть,будет я:меня,мне мы:нас,нам он:его,ему и в на не с по за это:этот,эта новый:новая,новые,нового вчера завтра человек:люди,людей счет:счета,счетов деньги:денег йод:йода отправить:отправлю,отправил',
)
def write(name, lines):
    b = ''.join(l + '\n' for l in sorted(set(lines))).encode()
    with open(f'pairs/{name}.tsv.gz', 'wb') as f: f.write(gzip.compress(b, 9, mtime=0))
    return hashlib.sha256(b).hexdigest()
src, langs = [], []
common = dict(licence='CC-BY-4.0', licence_url='', attribution='the authors of this repository', version='1', url='', sha256='', bytes=0, kind='')
for tag, title, script in (('en','English','Latin'),('nl','Dutch','Latin'),('ru','Russian','Cyrillic')):
    pairs, count = [], {}
    for i, e in enumerate(FORMS[tag].split()):
        base, _, fs = e.partition(':')
        for f in [base] + [x for x in fs.split(',') if x]:
            pairs += [f'{f}\t{base}', f'{base}\t{base}']; count[f] = count.get(f, 0) + 1000
    for w in dict(en='the a and we you to of in is not', nl='de het een en we je van in is niet', ru='и в на не с я мы это по за')[tag].split(): count[w] = 20000
    src.append(dict(common, id='small-' + tag, pairs_sha256=write('small-' + tag, pairs)))
    src.append(dict(common, id='count-' + tag, pairs_sha256=write('count-' + tag, [f'{w}\t{n}' for w, n in count.items()])))
    langs.append(dict(tag=tag, name=title, sources=['small-' + tag], scripts=[script], frequency='count-' + tag))
json.dump(src, open('sources.json', 'w'), indent=1); json.dump(langs, open('languages.json', 'w'), indent=1)
