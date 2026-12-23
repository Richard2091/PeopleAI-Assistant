from pathlib import Path
from zipfile import ZipFile, ZipInfo, ZIP_DEFLATED
from hashlib import sha256
import plistlib
import re
version = re.search(r'const version = "([0-9]+[.][0-9]+[.][0-9]+)"', Path('installer.go').read_text(encoding='utf8'))[1]
prefix = f'PeopleAI-v{version}'
root = Path('dist')
outputs = []
for arch in ['arm64','amd64']:
    binary = root / ('PeopleAI-macOS-' + arch)
    target = root / f'{prefix}-macOS-{arch}.zip'
    with ZipFile(target,'w') as z:
        def add(name,data,mode):
            entry = ZipInfo('人民的AI.app/Contents/' + name)
            entry.create_system = 3
            entry.external_attr = (0o100000 | mode) << 16
            z.writestr(entry,data,compress_type=ZIP_DEFLATED)
        add('MacOS/PeopleAI',binary.read_bytes(),0o755)
        add('Resources/PeopleAI.icns',(root/'PeopleAI.icns').read_bytes(),0o644)
        add('Info.plist',plistlib.dumps(dict(CFBundleIdentifier='cn.404exception.peopleai',
            CFBundleName='人民的AI',CFBundleExecutable='PeopleAI',CFBundleIconFile='PeopleAI.icns',
            CFBundleVersion='10',CFBundleShortVersionString=version,CFBundlePackageType='APPL',NSHighResolutionCapable=True,NSAppTransportSecurity={'NSAllowsLocalNetworking':True},CFBundleURLTypes=[{'CFBundleURLName':'cn.404exception.peopleai','CFBundleURLSchemes':['peopleai']}],CFBundleDisplayName='人民的AI')),0o644)
    outputs.extend([root / f'{prefix}-Windows-{arch}.exe',target])
(root / f'{prefix}-SHA256SUMS.txt').write_text(''.join(sha256(p.read_bytes()).hexdigest()+'  '+p.name+'\n' for p in outputs),encoding='ascii')
