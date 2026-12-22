import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import test from 'node:test';
import { pathToFileURL } from 'node:url';

function loadCosXml() {
    const frontendRequire = createRequire(new URL('../package.json', import.meta.url));
    const toolkitRequire = createRequire(frontendRequire.resolve('@gate/ci-toolkit/package.json'));
    const cosRequire = createRequire(toolkitRequire.resolve('cos-nodejs-sdk-v5/package.json'));
    const parserManifest = new URL('../package.json', pathToFileURL(cosRequire.resolve('fast-xml-parser')));
    return {
        util: cosRequire('./sdk/util.js'),
        parserVersion: JSON.parse(readFileSync(parserManifest, 'utf8')).version,
    };
}

test('锁文件只解析 fast-xml-parser 5.7.0，避免重新安装被拦截的版本', () => {
    const lockfile = readFileSync(new URL('../../../pnpm-lock.yaml', import.meta.url), 'utf8');
    const versions = [...lockfile.matchAll(/^  fast-xml-parser@([^:]+):$/gm)].map(match => match[1]);
    assert.deepEqual([...new Set(versions)], ['5.7.0']);
});

test('COS SDK 使用 5.7.0 解析列表响应，保留字符串、空白并解码 XML 实体', () => {
    const { util, parserVersion } = loadCosXml();
    assert.equal(parserVersion, '5.7.0');
    const parsed = util.xml2json('<?xml version="1.0"?><ListBucketResult xmlns="http://cos.tencentcloud.com/doc/2006-03-01/"><Name>assets</Name><IsTruncated>false</IsTruncated><Contents><Key>assets/a&amp;b.js</Key><Size>0014</Size></Contents><Contents><Key> 空格文件.js </Key><Size>2</Size></Contents></ListBucketResult>');
    assert.deepEqual(parsed.ListBucketResult, {
        Name: 'assets',
        IsTruncated: 'false',
        Contents: [{ Key: 'assets/a&b.js', Size: '0014' }, { Key: ' 空格文件.js ', Size: '2' }],
    });
});

test('COS SDK 分片上传 XML 保持 ETag、数组和特殊字符的读写结果', () => {
    const { util } = loadCosXml();
    const payload = {
        CompleteMultipartUpload: {
            Part: [{ PartNumber: '1', ETag: '"a&b"' }, { PartNumber: '2', ETag: '"second"' }],
        },
    };
    const xml = util.json2xml(payload);
    assert.match(xml, /&amp;/);
    assert.deepEqual(util.xml2json(xml), payload);
});
