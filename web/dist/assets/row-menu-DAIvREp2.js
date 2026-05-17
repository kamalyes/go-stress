import{c as f,r as u,j as l,V as g,a as x}from"./index-BxckRx47.js";/**
 * @license @tabler/icons-react v3.57.0 - MIT
 *
 * This source code is licensed under the MIT license.
 * See the LICENSE file in the root directory of this source tree.
 */const b=[["path",{d:"M4 12a1 1 0 1 0 2 0a1 1 0 1 0 -2 0",key:"svg-0"}],["path",{d:"M11 12a1 1 0 1 0 2 0a1 1 0 1 0 -2 0",key:"svg-1"}],["path",{d:"M18 12a1 1 0 1 0 2 0a1 1 0 1 0 -2 0",key:"svg-2"}]],m=f("outline","dots","Dots",b);/**
 * @license @tabler/icons-react v3.57.0 - MIT
 *
 * This source code is licensed under the MIT license.
 * See the LICENSE file in the root directory of this source tree.
 */const w=[["path",{d:"M5 19l2.757 -7.351a1 1 0 0 1 .936 -.649h12.307a1 1 0 0 1 .986 1.164l-.996 5.211a2 2 0 0 1 -1.964 1.625h-14.026a2 2 0 0 1 -2 -2v-11a2 2 0 0 1 2 -2h4l3 3h7a2 2 0 0 1 2 2v2",key:"svg-0"}]],M=f("outline","folder-open","FolderOpen",w);/**
 * @license @tabler/icons-react v3.57.0 - MIT
 *
 * This source code is licensed under the MIT license.
 * See the LICENSE file in the root directory of this source tree.
 */const y=[["path",{d:"M12 19h-7a2 2 0 0 1 -2 -2v-11a2 2 0 0 1 2 -2h4l3 3h7a2 2 0 0 1 2 2v3.5",key:"svg-0"}],["path",{d:"M16 19h6",key:"svg-1"}],["path",{d:"M19 16v6",key:"svg-2"}]],F=f("outline","folder-plus","FolderPlus",y);/**
 * @license @tabler/icons-react v3.57.0 - MIT
 *
 * This source code is licensed under the MIT license.
 * See the LICENSE file in the root directory of this source tree.
 */const k=[["path",{d:"M5 4h4l3 3h7a2 2 0 0 1 2 2v8a2 2 0 0 1 -2 2h-14a2 2 0 0 1 -2 -2v-11a2 2 0 0 1 2 -2",key:"svg-0"}]],L=f("outline","folder","Folder",k);function C(a){const s=new Map;for(const e of a)s.set(e.id,{...e,children:[]});const o=[];for(const e of s.values()){const r=e.parent_id?s.get(e.parent_id):void 0;r?r.children.push(e):o.push(e)}const n=e=>{e.sort((r,c)=>r.sort-c.sort||r.name.localeCompare(c.name,"zh-CN"));for(const r of e)n(r.children)};return n(o),o}function E(a,s){const o=s.trim().toLowerCase();return o?a.map(n=>({...n,children:E(n.children,s)})).filter(n=>n.name.toLowerCase().includes(o)||n.children.length>0):a}function N(a){const s=new Set,o=n=>{for(const e of n)e.children.length>0&&s.add(e.id),o(e.children)};return o(a),s}function j(a,s){const o=new Set([s]);let n=!0;for(;n;){n=!1;for(const e of a)e.parent_id&&o.has(e.parent_id)&&!o.has(e.id)&&(o.add(e.id),n=!0)}return o}function I({items:a,title:s="更多操作",width:o=168}){const n=u.useRef(null),[e,r]=u.useState(!1),[c,p]=u.useState({top:0,left:0});u.useEffect(()=>{if(!e)return;const t=()=>r(!1),d=i=>{i.key==="Escape"&&t()};return window.addEventListener("scroll",t,!0),window.addEventListener("resize",t),document.addEventListener("keydown",d),document.addEventListener("click",t),()=>{window.removeEventListener("scroll",t,!0),window.removeEventListener("resize",t),document.removeEventListener("keydown",d),document.removeEventListener("click",t)}},[e]);const h=t=>{if(t.stopPropagation(),e){r(!1);return}const d=n.current?.getBoundingClientRect();if(!d)return;const i=a.length*34+16,v=d.bottom+6+i>window.innerHeight?d.top-i-6:d.bottom+6;p({top:v,left:Math.max(8,d.right-o)}),r(!0)};return l.jsxs(l.Fragment,{children:[l.jsx("button",{ref:n,type:"button",className:"btn btn-xs btn-ghost",title:s,onClick:h,children:l.jsx(m,{size:14,stroke:2})}),e?g.createPortal(l.jsx("div",{className:"fixed z-[60] flex flex-col rounded-lg border border-border bg-card p-1 shadow-xl",style:{top:c.top,left:c.left,width:o},onClick:t=>t.stopPropagation(),children:a.map(t=>l.jsxs("button",{type:"button",disabled:t.disabled,className:x("flex items-center gap-2 rounded-md px-2.5 py-1.5 text-left text-xs transition",t.disabled?"cursor-not-allowed text-subtle opacity-60":t.danger?"text-[color:var(--danger)] hover:bg-muted":"text-muted-fg hover:bg-muted hover:text-foreground"),onClick:()=>{r(!1),t.onSelect()},children:[t.icon,t.label]},t.label))}),document.body):null]})}export{m as I,I as R,E as a,C as b,F as c,M as d,L as e,j as f,N as g};
