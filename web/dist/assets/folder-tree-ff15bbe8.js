import{c as a}from"./createReactComponent-931d49a9.js";/**
 * @license @tabler/icons-react v3.57.0 - MIT
 *
 * This source code is licensed under the MIT license.
 * See the LICENSE file in the root directory of this source tree.
 */const l=[["path",{d:"M5 19l2.757 -7.351a1 1 0 0 1 .936 -.649h12.307a1 1 0 0 1 .986 1.164l-.996 5.211a2 2 0 0 1 -1.964 1.625h-14.026a2 2 0 0 1 -2 -2v-11a2 2 0 0 1 2 -2h4l3 3h7a2 2 0 0 1 2 2v2",key:"svg-0"}]],p=a("outline","folder-open","FolderOpen",l);/**
 * @license @tabler/icons-react v3.57.0 - MIT
 *
 * This source code is licensed under the MIT license.
 * See the LICENSE file in the root directory of this source tree.
 */const c=[["path",{d:"M12 19h-7a2 2 0 0 1 -2 -2v-11a2 2 0 0 1 2 -2h4l3 3h7a2 2 0 0 1 2 2v3.5",key:"svg-0"}],["path",{d:"M16 19h6",key:"svg-1"}],["path",{d:"M19 16v6",key:"svg-2"}]],u=a("outline","folder-plus","FolderPlus",c);/**
 * @license @tabler/icons-react v3.57.0 - MIT
 *
 * This source code is licensed under the MIT license.
 * See the LICENSE file in the root directory of this source tree.
 */const i=[["path",{d:"M5 4h4l3 3h7a2 2 0 0 1 2 2v8a2 2 0 0 1 -2 2h-14a2 2 0 0 1 -2 -2v-11a2 2 0 0 1 2 -2",key:"svg-0"}]],v=a("outline","folder","Folder",i);function _(t){const r=new Map;for(const e of t)r.set(e.id,{...e,children:[]});const o=[];for(const e of r.values()){const s=e.parent_id?r.get(e.parent_id):void 0;s?s.children.push(e):o.push(e)}const n=e=>{e.sort((s,d)=>s.sort-d.sort||s.name.localeCompare(d.name,"zh-CN"));for(const s of e)n(s.children)};return n(o),o}function h(t,r){const o=r.trim().toLowerCase();return o?t.map(n=>({...n,children:h(n.children,r)})).filter(n=>n.name.toLowerCase().includes(o)||n.children.length>0):t}function m(t){const r=new Set,o=n=>{for(const e of n)e.children.length>0&&r.add(e.id),o(e.children)};return o(t),r}function F(t,r){const o=new Set([r]);let n=!0;for(;n;){n=!1;for(const e of t)e.parent_id&&o.has(e.parent_id)&&!o.has(e.id)&&(o.add(e.id),n=!0)}return o}export{u as I,h as a,_ as b,p as c,v as d,m as e,F as f};
