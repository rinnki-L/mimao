// 源级变量表单测：按源隔离、快照拷贝、同值幂等、clear 语义。
import 'package:flutter_test/flutter_test.dart';
import 'package:mimao/novel/engine/source_variables.dart';

void main() {
  test('按源隔离：同名变量不同源互不串', () {
    final store = NovelSourceVariables();
    store.put('srcA', 'bid', 'AAA');
    store.put('srcB', 'bid', 'BBB');
    expect(store.get('srcA', 'bid'), 'AAA');
    expect(store.get('srcB', 'bid'), 'BBB');
    expect(store.get('srcC', 'bid'), '');
  });

  test('快照是拷贝：改它不影响持久表', () {
    final store = NovelSourceVariables();
    store.put('src', 'k', 'v');
    final snapshot = store.snapshot('src');
    snapshot['k'] = 'mutated';
    snapshot['new'] = 'x';
    expect(store.get('src', 'k'), 'v');
    expect(store.get('src', 'new'), '');
  });

  test('写同值幂等、空 key/源 key 被忽略', () {
    final store = NovelSourceVariables();
    store.put('src', 'k', 'v');
    store.put('src', 'k', 'v');
    expect(store.snapshot('src'), <String, String>{'k': 'v'});
    store.put('', 'k', 'v');
    store.put('src', '', 'v');
    expect(store.snapshot(''), isEmpty);
    expect(store.snapshot('src'), <String, String>{'k': 'v'});
  });

  test('clear 只清指定源，clearAll 清全部', () {
    final store = NovelSourceVariables();
    store.put('a', 'k', '1');
    store.put('b', 'k', '2');
    store.clear('a');
    expect(store.get('a', 'k'), '');
    expect(store.get('b', 'k'), '2');
    store.clearAll();
    expect(store.get('b', 'k'), '');
  });
}
