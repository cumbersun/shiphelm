import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import {
    DEFAULT_NIMBUS_APPLICATIONS_URL,
    openNimbusApplicationsList,
    resolveNimbusApplicationsUrl,
} from './nimbusApplicationsLink.ts';

const boardPageV5Source = readFileSync(new URL('./BoardPageV5.tsx', import.meta.url), 'utf8');
const buttonSource = readFileSync(new URL('./NimbusApplicationsLinkButton.tsx', import.meta.url), 'utf8');

test('defaults to the Demo Nimbus applications list', () => {
    assert.equal(DEFAULT_NIMBUS_APPLICATIONS_URL, 'https://nimbus.fulltrust.link/applications');
    assert.equal(resolveNimbusApplicationsUrl(), DEFAULT_NIMBUS_APPLICATIONS_URL);
    assert.equal(resolveNimbusApplicationsUrl('  '), DEFAULT_NIMBUS_APPLICATIONS_URL);
});

test('uses the environment URL when it is a safe http(s) address', () => {
    assert.equal(
        resolveNimbusApplicationsUrl('https://nimbus.example.com/applications'),
        'https://nimbus.example.com/applications',
    );
});

test('rejects unsafe or invalid jump targets', () => {
    assert.equal(resolveNimbusApplicationsUrl('javascript:alert(1)'), '');
    assert.equal(resolveNimbusApplicationsUrl('not a url'), '');
});

test('opens the list in a new tab without tokens or requirement context', () => {
    const opened: Array<[string, string, string]> = [];
    assert.equal(openNimbusApplicationsList((url, target, features) => {
        opened.push([String(url), String(target), String(features)]);
        return null;
    }), true);
    assert.deepEqual(opened, [[
        DEFAULT_NIMBUS_APPLICATIONS_URL,
        '_blank',
        'noopener,noreferrer',
    ]]);
    assert.equal(opened[0][0].includes('token'), false);
    assert.equal(opened[0][0].includes('requirement'), false);
});

test('requirement detail header mounts the Nimbus shortcut', () => {
    assert.match(
        boardPageV5Source,
        /beforeClose=\{<NimbusApplicationsLinkButton \/>\}/,
    );
    assert.doesNotMatch(boardPageV5Source, /<NimbusApplicationsLinkButton[\s\S]{0,200}<DetailHeaderActions/);
    assert.match(boardPageV5Source, /copy=\{\{ onClick: \(\) => \{[\s\S]{0,400}链接已复制/);
    assert.match(buttonSource, /aria-label="前往云枢应用管理"/);
    assert.match(buttonSource, /label="前往云枢应用管理"/);
    assert.match(buttonSource, /data-nimbus-icon="true"/);
    assert.match(buttonSource, /<IconCloudShare/);
    assert.doesNotMatch(buttonSource, /nimbus\.png|<img/);
    assert.doesNotMatch(buttonSource, /token|aicp_token|Authorization/i);
    assert.doesNotMatch(buttonSource, /requirementId|codrive_requirement/i);
});

test('does not leak the Nimbus shortcut into shared detail header styles', () => {
    const sharedHeaderCss = readFileSync(new URL('../../ui/detailDrawerHeader.css', import.meta.url), 'utf8');
    assert.doesNotMatch(sharedHeaderCss, /nimbus-applications-link|button img/);
});
