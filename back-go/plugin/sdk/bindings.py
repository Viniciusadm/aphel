import re,sys
src=open(sys.argv[1]).read()
types=re.search(r'interface types \{(.*?)\n\}',src,re.S)[1]
host=re.search(r'interface host \{(.*?)\n\}',src,re.S)[1]
world=re.search(r'world plugin \{(.*?)\n\}',src,re.S)[1]
sn=lambda s:s.replace('-','_'); pa=lambda s:''.join(x.capitalize() for x in s.split('-'))
prim={'string':'String','bool':'bool','u16':'u16','u32':'u32','u64':'u64','s64':'i64','u8':'u8','_':'()'}
def split(s):
    out=[];d=0;c=''
    for ch in s:
        if ch=='<':d+=1
        if ch=='>':d-=1
        if ch==',' and d==0: out.append(c.strip());c=''
        else: c+=ch
    if c.strip(): out.append(c.strip())
    return out
def ty(t,pre='types::'):
    t=t.strip()
    if t in prim: return prim[t]
    m=re.match(r'(\w+)<(.*)>$',t,re.S)
    if m:
        a=[ty(x,pre) for x in split(m[2])]
        return {'list':f'Vec<{a[0]}>','option':f'Option<{a[0]}>','tuple':'('+', '.join(a)+')','result':f'Result<{", ".join(a)}>'}[m[1]]
    return pre+pa(t)
def ref(t):
    t=t.strip()
    if t=='string': return '&str'
    if t in prim: return prim[t]
    m=re.match(r'(\w+)<(.*)>$',t,re.S)
    if m and m[1]=='list': return f'&[{ty(m[2])}]'
    if m and m[1]=='option': return f'Option<{ref(m[2])}>'
    return '&'+ty(t)
o=['pub mod aphel {\npub mod plugin {\npub mod types {\nuse serde::{Deserialize, Serialize};']
for kind,name,body in re.findall(r'(record|enum) ([\w-]+) \{(.*?)\n  \}',types,re.S):
    f=split(body.replace('\n',' '))
    if kind=='enum': o.append(f'#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]\n#[serde(rename_all = "kebab-case")]\npub enum {pa(name)} {{ '+', '.join(pa(x) for x in f)+' }')
    else:
        o.append(f'#[derive(Debug, Clone, Serialize, Deserialize)]\npub struct {pa(name)} {{')
        for x in f:
            n,t=x.split(':',1);t=t.strip()
            if t=='list<u8>': o.append('#[serde(with = "crate::codec::bytes")]')
            if t=='option<list<u8>>': o.append('#[serde(with = "crate::codec::optional_bytes")]')
            if t=='list<list<u8>>': o.append('#[serde(with = "crate::codec::list_of_bytes")]')
            o.append(f'pub {sn(n)}: {ty(t,"")},')
        o.append('}')
o.append('}\npub mod host {\nuse super::types;\nuse crate::codec;')
hf=re.findall(r'([\w-]+): func\((.*?)\)(?: -> (.*?))?;',host)
for n,ps,rt in hf:
    a=[x.split(':',1) for x in split(ps)]
    sig=', '.join(f'{sn(k)}: {ref(t)}' for k,t in a)
    enc=', '.join(f'codec::Bytes({sn(k)})' if t.strip()=='list<u8>' else sn(k) for k,t in a)
    tup=f'({enc},)' if a else '()'
    rt=(rt or '').strip()
    inner=re.match(r'result<(.*), plugin-error>$',rt)
    if inner:
        it=inner[1]
        if it=='tuple<string, list<u8>>': o.append(f'pub fn {sn(n)}({sig}) -> Result<(String, Vec<u8>), types::PluginError> {{ let (head, body): (String, codec::OwnedBytes) = codec::fallible("{n}", &{tup})?; Ok((head, body.0)) }}')
        else: o.append(f'pub fn {sn(n)}({sig}) -> Result<{ty(it)}, types::PluginError> {{ codec::fallible("{n}", &{tup}) }}')
    else: o.append(f'pub fn {sn(n)}({sig}){" -> "+ty(rt) if rt else ""} {{ codec::infallible("{n}", &{tup}) }}')
o.append('}\n}\n}\npub use aphel::plugin::types::*;\npub trait Guest {')
ef=re.findall(r'export ([\w-]+): func\((.*?)\) -> result<(.*?), plugin-error>;',world)
for n,ps,rt in ef:
    o.append(f'fn {sn(n)}('+', '.join(f'{sn(x.split(":",1)[0])}: {ty(x.split(":",1)[1],"")}' for x in split(ps))+f') -> Result<{ty(rt,"")}, PluginError>;')
o.append('}\npub fn dispatch<G: Guest>(name: &str, input: &[u8]) -> Vec<u8> {\nmatch name {')
for n,ps,rt in ef:
    ks=[sn(x.split(':',1)[0]) for x in split(ps)]
    o.append(f'"{n}" => crate::codec::serve(input, |({", ".join(ks)},)| G::{sn(n)}({", ".join(ks)})),')
o.append('_ => crate::codec::unknown_export(name),\n}\n}')
open(sys.argv[2],'w').write('\n'.join(o)+'\n')
print(len(hf),'funcoes do host,',len(ef),'exports')
