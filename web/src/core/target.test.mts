import test from 'node:test'
import assert from 'node:assert/strict'
import {documentLink} from './target.mts'

test('latest and pinned links keep IDs escaped', () => {
  assert.equal(documentLink({documentId:'hero-07'}), '/docs/hero-07')
  assert.equal(documentLink({documentId:'a/b',versionId:'1',anchor:{kind:'page',page:3}}), '/docs/a%2Fb?v=1&page=3')
  assert.equal(documentLink({documentId:'x',versionId:'2',anchor:{kind:'cell',sheetId:'id &',cell:'b27'}}), '/docs/x?v=2&sheet=id+%26&cell=B27')
})
test('reject invalid anchors', () => {
  for (const page of [-1,0,1.3,NaN,Infinity]) assert.throws(()=>documentLink({documentId:'d',versionId:'1',anchor:{kind:'page',page}}))
  for (const cell of ['A0','2','A2:B3',' ']) assert.throws(()=>documentLink({documentId:'d',versionId:'1',anchor:{kind:'cell',sheetId:'x',cell}}))
  assert.throws(()=>documentLink({documentId:' ',versionId:'1'}))
  for (const id of ['.', '..']) assert.throws(()=>documentLink({documentId:id}))
  assert.throws(()=>documentLink({documentId:'a',versionId:''}))
  // @ts-expect-error malformed untrusted input
  assert.throws(()=>documentLink({documentId:'d',anchor:{kind:'page',page:1}}))
})
