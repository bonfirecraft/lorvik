const fs = require('fs')
const vm = require('vm')
const path = require('path')
const runTscMod = require('@volar/typescript/lib/quickstart/runTsc')
const vueTsc = require('vue-tsc/index.js')

runTscMod.runTsc = function (tscPath, options, getLanguagePlugins, typescriptObject) {
  runTscMod.getLanguagePlugins = getLanguagePlugins
  const exts = Array.isArray(options) ? options : options.extraSupportedExtensions
  const rmExts = Array.isArray(options) ? [] : options.extraExtensionsToRemove
  const proxyApiPath = require.resolve('@volar/typescript/lib/node/proxyCreateProgram')
  const realTsc = path.join(path.dirname(tscPath), '_tsc.js')
  const raw = fs.readFileSync(realTsc, 'utf8')
  const patched = runTscMod.transformTscContent(
    raw,
    proxyApiPath,
    exts,
    rmExts,
    require.resolve('@volar/typescript/lib/quickstart/runTsc'),
    typescriptObject,
  )
  const mod = { exports: {} }
  const fn = vm.runInThisContext('(function(exports, require, module, __filename, __dirname){' + patched + '\n})', {
    filename: realTsc,
  })
  fn(mod.exports, require, mod, realTsc, path.dirname(realTsc))
  return mod.exports
}

const extra = process.argv.slice(2)
process.argv = [process.argv[0], 'vue-tsc', ...(extra.length ? extra : ['-b'])]
vueTsc.run()
