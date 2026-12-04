console.log(String(Object.hasOwn(new Error('x', { cause: 1 }), 'cause')));
