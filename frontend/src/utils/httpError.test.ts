import assert from 'node:assert/strict'
import test from 'node:test'
import { httpErrorMessage, isHtmlResponse } from './httpError'

const gatewayPage = '<html><head><meta charset="utf-8"><title>错误请求</title></head><body><img src="//s1.zhuanstatic.com/errordef/up400.png"></body></html>'
const fallback = '服务器返回了错误页面（HTTP 400）'

test('recognizes the reported gateway page with or without Content-Type', () => {
  assert.equal(isHtmlResponse(gatewayPage), true)
  assert.equal(isHtmlResponse(gatewayPage, 'text/html; charset=utf-8'), true)
  assert.equal(isHtmlResponse('\uFEFF \n<!-- gateway -->\n<!DOCTYPE HTML><html>'), true)
  assert.equal(isHtmlResponse('<div>Bad gateway</div>', 'TEXT/HTML'), true)
})

test('replaces HTML bodies and nested HTML messages with a readable fallback', () => {
  for (const data of [gatewayPage, { error: gatewayPage }, { error: { message: gatewayPage } }, { message: gatewayPage }]) {
    assert.equal(httpErrorMessage(data, fallback), fallback)
  }
})

test('preserves specific validation errors and normal text responses', () => {
  assert.equal(httpErrorMessage({ error: { message: 'SKILL.md is missing' }, message: 'generic' }, fallback), 'SKILL.md is missing')
  assert.equal(httpErrorMessage({ error: 'Permission denied' }, fallback), 'Permission denied')
  assert.equal(httpErrorMessage({ message: 'Invalid zip' }, fallback), 'Invalid zip')
  assert.equal(httpErrorMessage('upstream unavailable', fallback), 'upstream unavailable')
  assert.equal(isHtmlResponse('Expected <html> as text'), false)
  assert.equal(isHtmlResponse({ data: gatewayPage }, 'text/html'), false)
})

test('does not turn absent or non-string errors into raw objects', () => {
  for (const data of [null, undefined, '', [], { error: 123 }, { message: {} }]) {
    assert.equal(httpErrorMessage(data, fallback), undefined)
  }
})
