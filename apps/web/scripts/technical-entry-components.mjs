import ts from 'typescript';

// Resolve the component that is actually rendered, including imports through
// barrels. A module loader or re-export on its own does not mount an entry.
export function createComponentResolver(program){
  const checker=program.getTypeChecker();
  const target=symbol=>symbol && (symbol.flags & ts.SymbolFlags.Alias ? checker.getAliasedSymbol(symbol) : symbol);

  function reactFactory(expr,name){
    const ref=ts.isPropertyAccessExpression(expr)?expr.name:expr;
    const symbol=target(checker.getSymbolAtLocation(ref));
    return symbol?.name===name && symbol.declarations?.some(d=>/[/\\]node_modules[/\\](?:@types[/\\])?react[/\\]/.test(d.getSourceFile().fileName));
  }

  function lazyTarget(loader,seen){
    if(!loader || !(ts.isArrowFunction(loader)||ts.isFunctionExpression(loader)))return;
    const body=ts.isBlock(loader.body)?loader.body.statements.find(ts.isReturnStatement)?.expression:loader.body;
    if(!body||!ts.isCallExpression(body))return;
    if(body.expression.kind===ts.SyntaxKind.ImportKeyword){
      const module=checker.getSymbolAtLocation(body.arguments[0]);
      if(module)return symbolName(checker.getExportsOfModule(module).find(s=>s.name==='default'),seen);
    }
    if(ts.isPropertyAccessExpression(body.expression)&&body.expression.name.text==='then'){
      const callback=body.arguments[0];
      if(callback&&(ts.isArrowFunction(callback)||ts.isFunctionExpression(callback))){
        let selected=callback.body;
        if(ts.isBlock(selected))selected=selected.statements.find(ts.isReturnStatement)?.expression;
        if(selected&&ts.isParenthesizedExpression(selected))selected=selected.expression;
        if(selected&&ts.isObjectLiteralExpression(selected)){
          const prop=selected.properties.find(p=>ts.isPropertyAssignment(p)&&p.name.getText()==='default');
          if(prop)return componentName(prop.initializer,seen);
        }
      }
    }
  }

  function symbolName(input,seen){
    const symbol=target(input);
    if(!symbol||seen.has(symbol))return;
    seen.add(symbol);
    const decl=symbol.valueDeclaration||symbol.declarations?.[0];
    if(!decl)return;
    if(ts.isExportAssignment(decl))return componentName(decl.expression,seen);
    if(ts.isVariableDeclaration(decl)&&decl.initializer){
      const init=decl.initializer;
      if(ts.isCallExpression(init)&&reactFactory(init.expression,'lazy'))return lazyTarget(init.arguments[0],seen);
      if(ts.isIdentifier(init)||ts.isPropertyAccessExpression(init))return componentName(init,seen);
    }
    return decl.name?.getText();
  }

  function componentName(expr,seen=new Set()){
    if(!expr)return;
    const tag=ts.isPropertyAccessExpression(expr)?expr.name:expr;
    return symbolName(checker.getSymbolAtLocation(tag),seen)||tag.getText();
  }

  return function render(node){
    if(ts.isJsxOpeningElement(node)||ts.isJsxSelfClosingElement(node)){
      return {tag:componentName(node.tagName),props:node.attributes.properties};
    }
    if(ts.isCallExpression(node)&&node.arguments.length&&reactFactory(node.expression,'createElement')){
      const attributes=node.arguments[1];
      return {tag:componentName(node.arguments[0]),props:attributes&&ts.isObjectLiteralExpression(attributes)?attributes.properties:[]};
    }
  };
}

// Use the enclosing module-level component, not an inner render callback.
export function owningComponent(node){
  let top=node;
  while(top.parent&&!ts.isSourceFile(top.parent))top=top.parent;
  if(ts.isFunctionDeclaration(top)||ts.isClassDeclaration(top))return top.name?.text;
  if(ts.isVariableStatement(top)){
    return top.declarationList.declarations.find(d=>d.pos<=node.pos&&d.end>=node.end)?.name.getText();
  }
}
