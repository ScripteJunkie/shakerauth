// Draws the gradients and shapes in ../static/wallpapers. This isn't part of the app: ../static/wallpapers/CREDITS.md says more.
import { head, tail } from '../src/shaders'

const grain = `
float rnd(vec2 p){vec3 q=fract(vec3(p.xyx)*.1031);q+=dot(q,q.yzx+33.33);return fract((q.x+q.y)*q.z);}
float speck(vec2 u){return rnd(u*r)+rnd(u*r+411.)-1.;}`

// The edge of something huge, lit from behind.
const dusk = `
vec3 scene(vec2 p,vec2 u){float W=r.x/r.y;vec2 o=vec2(W*.62,-1.02);float d=length(p-o)-1.42;
float side=smoothstep(-.9,.55,p.x-W*.4);
vec3 sky=mix(vec3(.05,.045,.17),vec3(.02,.02,.07),smoothstep(0.,.65,d));
sky+=ramp(1.-clamp(d*2.1,0.,1.),vec3(0),vec3(.16,.09,.42),vec3(.72,.24,.5),vec3(1.,.62,.42))*exp(-max(d,0.)*4.6)*(.25+.85*side);
vec3 body=mix(vec3(.02,.018,.06),vec3(.2,.08,.27),exp(d*5.5)*side);body+=vec3(1.,.55,.4)*exp(d*34.)*.5*side;
return mix(body,sky,smoothstep(-.002,.002,d))+vec3(1.,.86,.75)*exp(-abs(d)*150.)*.62*side+speck(u)*.05;}`

// Curved sheets, each throwing a shadow on the one below.
const ember = `
vec3 scene(vec2 p,vec2 u){vec3 c=vec3(.13,.02,.06);float W=r.x/r.y;
for(int i=0;i<8;i++){float k=float(i)/7.;vec2 o=vec2(W*(-.12+.1*k),1.28-.16*k);float R=1.72-.185*float(i);
vec2 q=p-o;float a=atan(q.y,q.x),d=length(q)-R-.055*sin(a*3.+k*5.)-.03*sin(a*5.+k*9.);
float sh=exp(-max(d,0.)*13.)*.62;c*=1.-sh;
float in_=smoothstep(.0016,-.0016,d),v=clamp(-d*2.6,0.,1.);
vec3 s=ramp(k*.72+.16-v*.34+.12*sin(a*2.+k*3.),vec3(.2,.02,.1),vec3(.62,.08,.13),vec3(.95,.3,.1),vec3(1.,.66,.28));
s+=vec3(1.,.75,.5)*exp(-max(-d,0.)*70.)*.2;c=mix(c,s*(.72+.28*(1.-v)),in_);}
return c*.94+speck(u)*.03;}`

const lagoon = `
vec3 deep(vec2 p){float W=r.x/r.y;vec3 c=mix(vec3(.01,.09,.16),vec3(.01,.05,.13),p.y);vec2 a=p-vec2(W*.22,.28),b=p-vec2(W*.62,.78),d=p-vec2(W*.9,.24);
c+=vec3(.05,.72,.62)*exp(-dot(a,a)*6.)*.9;c+=vec3(.05,.35,.85)*exp(-dot(b,b)*6.)*.85;c+=vec3(.75,.9,.55)*exp(-dot(d,d)*9.)*.55;c+=vec3(0.,.4,.5)*exp(-pow(p.x-W*.5+(p.y-.5)*.5,2.)*20.)*.35;return c;}
vec3 scene(vec2 p,vec2 u){vec2 q=mat2(.966,-.259,.259,.966)*p;float n=15.,x=q.x*n,f=fract(x)-.5;
vec3 c=vec3(0);for(int i=0;i<3;i++){float j=(float(i)-1.)*.012;c[i]=deep(p+vec2(sin(f*3.1416)*(.2+j)-f*.04,f*.07))[i];}
c*=.68+.42*smoothstep(.5,-.42,f);c+=vec3(.6,.95,1.)*smoothstep(.05,0.,abs(f+.43))*.07;
return c/(1.+.25*c)+speck(u)*.022;}`

const orchid = `
vec3 scene(vec2 p,vec2 u){vec2 q=p*1.05+vec2(.3,.1);for(int i=1;i<6;i++){float k=float(i);q+=.42/k*sin(k*1.5*q.yx+vec2(k*1.3,k*2.1+1.));}
float h=.5+.5*sin(q.x*1.7+q.y*1.3),m=.5+.5*sin(q.y*2.1-q.x*.6+1.);
vec3 c=ramp(h,vec3(.11,.05,.33),vec3(.38,.12,.68),vec3(.88,.28,.62),vec3(1.,.66,.62));
c=mix(c,vec3(.16,.2,.78),smoothstep(.55,1.,m)*.6);c*=.6+.46*smoothstep(0.,.7,h*.6+m*.4);
return c*.92+speck(u)*.075;}`

// Frosted discs over each other.
const moss = `
vec3 scene(vec2 p,vec2 u){float W=r.x/r.y;vec3 c=mix(vec3(.025,.075,.07),vec3(.05,.13,.09),u.x);
for(int i=0;i<5;i++){float k=float(i);vec2 o=vec2(W*(.12+.2*k),.5+.27*sin(k*2.2+.5));float R=.5-.055*abs(k-1.5),d=length(p-o)-R;
vec2 q=(p-o)/R;float l=clamp(.5+.62*dot(q,normalize(vec2(.55,-.83))),0.,1.);
vec3 a=ramp(l*.85+k*.03,vec3(.02,.12,.11),vec3(.08,.32,.2),vec3(.5,.58,.22),vec3(.98,.82,.42));
c*=1.-.35*exp(-max(d,0.)*16.);
c=mix(c,a,smoothstep(.0016,-.0016,d)*(.38+.5*l));c+=vec3(.95,1.,.75)*smoothstep(.006,0.,abs(d))*l*.16;}
return c*.92+speck(u)*.05;}`

const slate = `
float fold(vec2 p){vec2 q=mat2(.8,-.6,.6,.8)*p;q.y+=.16*sin(q.x*2.2+.6)+.07*sin(q.x*5.1);float x=q.y*4.6;return x;}
vec3 scene(vec2 p,vec2 u){float x=fold(p),f=fract(x),i=floor(x);
float up=pow(f,1.7),e=smoothstep(0.,.012,f)*smoothstep(1.,.988,f);
vec3 c=mix(vec3(.05,.06,.09),vec3(.36,.41,.52),up*(.55+.35*hash(vec2(i,3.))));
c=mix(c,c*vec3(1.12,.96,1.1),hash(vec2(i,8.)));c*=.8+.35*u.x*(1.-u.y)+.2*(1.-u.x);c+=vec3(.7,.8,1.)*(1.-smoothstep(0.,.02,1.-f))*.1*e;
return c*.95+speck(u)*.035;}`

/** Colors folded into each other, with film grain. `a` to `d` go from dark to light, and `e` washes over them. */
const noisy = (seed: string, scale: number, a: string, b: string, c: string, d: string, e: string) => `
vec3 scene(vec2 p,vec2 u){vec2 q=p*float(${scale})+vec2(${seed});for(int i=1;i<6;i++){float k=float(i);q+=.42/k*sin(k*1.5*q.yx+vec2(k*1.3,k*2.1+1.));}
float h=.5+.5*sin(q.x*1.7+q.y*1.3),m=.5+.5*sin(q.y*2.1-q.x*.6+1.);
vec3 c=ramp(h,vec3(${a}),vec3(${b}),vec3(${c}),vec3(${d}));c=mix(c,vec3(${e}),smoothstep(.5,1.,m)*.65);
return c*(.49+.4*smoothstep(0.,.7,h*.6+m*.4))*(1.-.22*u.y)+speck(u)*.085;}`
const tide = noisy('2.3,.6', 0.9, '.02,.05,.2', '.03,.2,.55', '.1,.55,.75', '.26,.7,.72', '.04,.1,.42')
const fern = noisy('5.1,1.9', 0.95, '.02,.1,.1', '.05,.3,.22', '.4,.58,.25', '.9,.88,.5', '.02,.2,.26')
const coral = noisy('7.4,3.2', 0.85, '.25,.04,.16', '.7,.12,.2', '.98,.4,.25', '1.,.76,.5', '.45,.06,.32')
const smoke = noisy('1.2,4.1', 1.1, '.03,.035,.05', '.13,.14,.18', '.36,.37,.42', '.78,.77,.78', '.08,.09,.13')
const honey = noisy('6.3,.9', 1, '.16,.06,.03', '.5,.2,.05', '.9,.52,.12', '1.,.84,.48', '.35,.1,.08')

// A ring of light.
const halo = `
vec3 scene(vec2 p,vec2 u){vec2 q=p-vec2(r.x/r.y*.5,.36);float d=length(q)-.42,a=atan(q.y,q.x);
float w=.5+.5*sin(a+2.4),b=exp(-abs(d)*mix(16.,5.5,w))*(.35+.65*w);
vec3 c=mix(vec3(.025,.03,.08),vec3(.05,.025,.1),u.y);
c+=ramp(.5+.5*sin(a*1.+.6),vec3(.1,.25,1.),vec3(.45,.2,1.),vec3(1.,.25,.5),vec3(1.,.55,.25))*b*.95*smoothstep(0.,.34,length(q));
c*=1.-.45*exp(-pow(max(-d,0.)-.42,2.)*14.);return c/(1.+.35*c)+speck(u)*.085;}`

// A blurred sun.
const flare = `
vec3 scene(vec2 p,vec2 u){float W=r.x/r.y;vec2 q=p-vec2(W*.5,.2);float d=length(q*vec2(.8,1.));
vec3 c=ramp(1.-d*1.05,vec3(.07,.05,.24),vec3(.36,.1,.5),vec3(.95,.28,.3),vec3(1.,.72,.38));
c=mix(c,vec3(.08,.1,.4),exp(-pow(length(p-vec2(W*.05,1.)),2.)*2.5)*.7);
return c*.9+speck(u)*.085;}`

/** Solid objects under a big soft light. `map` gives the distance to them, and which one is nearest. */
const solid = (map: string, skin: string, back: string, gloss = 0.35) => `
mat2 rot(float a){float c=cos(a),s=sin(a);return mat2(c,-s,s,c);}
float smax(float a,float b,float k){float h=max(k-abs(a-b),0.)/k;return max(a,b)+h*h*k*.25;}
${map}
vec3 nor(vec3 p){vec2 e=vec2(.0008,0);return normalize(vec3(map(p+e.xyy).x-map(p-e.xyy).x,map(p+e.yxy).x-map(p-e.yxy).x,map(p+e.yyx).x-map(p-e.yyx).x));}
float shade(vec3 p,vec3 l){float v=1.,d=.02;for(int i=0;i<40;i++){float h=map(p+l*d).x;v=min(v,.5+.5*h/(.16*d));if(v<0.||d>4.)break;d+=clamp(h,.012,.14);}v=clamp(v,0.,1.);return v*v*(3.-2.*v);}
float near(vec3 p,vec3 n){float o=0.,k=1.;for(int i=1;i<7;i++){float h=.035*float(i);o+=(h-map(p+n*h).x)*k;k*=.78;}return clamp(1.-1.7*o,0.,1.);}
${skin}
${back}
vec3 look(vec2 f){vec2 v=(f-.5*r)/r.y;vec3 o=vec3(v*.35,5.),d=normalize(vec3(v*.95,-3.2));float z=2.;vec2 h;
for(int i=0;i<220;i++){h=map(o+d*z);if(h.x<.0006||z>14.)break;z+=h.x*.6;}
if(z>14.)return back(v);
vec3 p=o+d*z,n=nor(p),l=normalize(vec3(-.55,.75,.62));float s=shade(p+n*.004,l),a=near(p,n),k=max(dot(n,l),0.),e=pow(1.-max(dot(n,-d),0.),3.);
vec3 c=skin(p,n,h.y);float g=pow(max(dot(n,normalize(l-d)),0.),42.);
return c*(k*s*.95+(.22+.2*n.y)*a+.1)+c*e*a*.55+vec3(1.,.95,.92)*g*s*float(${gloss});}
vec3 scene(vec2 p,vec2 u){vec3 c=vec3(0);for(int i=0;i<4;i++)c+=look(gl_FragCoord.xy+vec2(mod(float(i),2.)-.5,floor(float(i)/2.)-.5)*.5);
return c/4.+speck(u)*.02;}`

const bloom = solid(
  `vec2 map(vec3 p){p.y+=.8;float m=9.,id=0.;for(int i=0;i<13;i++){float k=float(i);vec3 q=p;q.xy=rot(-k*.4833-.2)*q.xy;q.x-=.06;q.yz=rot(.78)*q.yz;
float R=.98,c=abs(length(q-vec3(.55,.0,-.82))-R)-.011,e=(length((q.xy-vec2(.56,.0))/vec2(.6,.36))-1.)*.34;float d=smax(smax(c,e,.03),-.42-q.z,.03);if(d<m){m=d;id=k;}}return vec2(m,id);}`,
  `vec3 skin(vec3 p,vec3 n,float id){float d=length(p.xy+vec2(0.,.8));return ramp(d*.8+.12*n.x+.05*sin(id*2.),vec3(.03,.06,.5),vec3(.06,.22,.95),vec3(.2,.52,1.),vec3(.66,.86,1.));}`,
  `vec3 back(vec2 v){float d=length(v+vec2(0.,.12));return mix(vec3(.05,.13,.38),vec3(.012,.025,.09),smoothstep(0.,.85,d));}`,
)
const orbs = solid(
  `float ball(vec3 p,vec3 o,float R){return length(p-o)-R;}
vec2 map(vec3 p){vec2 m=vec2(p.z+.75,0.);float d;
d=ball(p,vec3(-1.12,-.42,-.05),.62);if(d<m.x)m=vec2(d,1.);d=ball(p,vec3(.95,-.55,-.2),.5);if(d<m.x)m=vec2(d,2.);d=ball(p,vec3(.02,-.86,.1),.4);if(d<m.x)m=vec2(d,3.);
d=ball(p,vec3(1.55,.35,-.35),.34);if(d<m.x)m=vec2(d,4.);d=ball(p,vec3(-.3,-.28,-.4),.24);if(d<m.x)m=vec2(d,5.);d=ball(p,vec3(-1.62,.62,-.4),.26);if(d<m.x)m=vec2(d,6.);d=ball(p,vec3(.42,-.12,-.5),.15);if(d<m.x)m=vec2(d,7.);return m;}`,
  `vec3 skin(vec3 p,vec3 n,float id){if(id<.5)return mix(vec3(.2,.1,.32),vec3(.32,.13,.36),smoothstep(1.,-1.,p.y));
float g=.5-.5*n.y;if(id<1.5)return mix(vec3(1.,.5,.36),vec3(.75,.16,.5),g);if(id<2.5)return mix(vec3(.5,.4,1.),vec3(.25,.16,.75),g);if(id<3.5)return mix(vec3(1.,.72,.4),vec3(.95,.35,.3),g);
if(id<4.5)return mix(vec3(1.,.45,.55),vec3(.6,.15,.5),g);if(id<5.5)return mix(vec3(.45,.6,1.),vec3(.25,.25,.8),g);return mix(vec3(.75,.45,1.),vec3(.4,.2,.75),g);}`,
  `vec3 back(vec2 v){return vec3(.2,.1,.3);}`,
  0.12,
)
const loops = solid(
  `float ring(vec3 p,float R,float w){return length(vec2(length(p.xy)-R,p.z))-w;}
vec2 map(vec3 p){vec2 m=vec2(9.,0.);p.y+=.3;for(int i=0;i<3;i++){float k=float(i);vec3 q=p-vec3((k-1.)*.82,.1*sin(k*2.+1.),0.);q.xz=rot(k<.5?.5:k<1.5?-.62:.45)*q.xz;q.yz=rot(k<.5?.35:k<1.5?-.3:.4)*q.yz;float d=ring(q,.6,.155);if(d<m.x)m=vec2(d,k);}return m;}`,
  `vec3 skin(vec3 p,vec3 n,float id){float a=.5+.5*sin(p.x*1.3+p.y*2.+id*1.7);return id<.5?mix(vec3(.05,.55,.6),vec3(.1,.85,.6),a):id<1.5?mix(vec3(.1,.35,.95),vec3(.15,.7,.95),a):mix(vec3(.3,.25,.95),vec3(.2,.5,1.),a);}`,
  `vec3 back(vec2 v){return mix(vec3(.03,.2,.26),vec3(.01,.04,.1),smoothstep(0.,.95,length(v+vec2(0.,.15))));}`,
  0.5,
)
const blocks = solid(
  `float tall(vec2 i){return .42*sin(i.x*.62+.8)*cos(i.y*.55-.4)+.2*sin(i.x*1.3+i.y*1.1);}
vec2 map(vec3 p){p.y+=.1;p.yz=rot(-.86)*p.yz;p.xy=rot(.785)*p.xy;float s=.36;vec2 i=floor(p.xy/s+.5);float m=9.,id=0.;
for(int y=-1;y<=1;y++)for(int x=-1;x<=1;x++){vec2 j=i+vec2(float(x),float(y));float h=tall(j);vec3 q=p-vec3(j*s,h-2.);vec3 b=abs(q)-vec3(s*.5-.05,s*.5-.05,1.96);float d=length(max(b,0.))+min(max(b.x,max(b.y,b.z)),0.)-.034;if(d<m){m=d;id=h;}}
return vec2(m*.8,id);}`,
  `vec3 skin(vec3 p,vec3 n,float id){return ramp(id*.85+.48,vec3(.12,.1,.42),vec3(.36,.16,.66),vec3(.9,.3,.45),vec3(1.,.64,.36))*mix(.82,.34,smoothstep(-.3,1.,p.y));}`,
  `vec3 back(vec2 v){return vec3(.05,.03,.12);}`,
  0.1,
)
const arches = solid(
  `vec2 map(vec3 p){vec2 m=vec2(p.z+.6,0.);vec2 o=p.xy-vec2(.0,-1.02);for(int i=0;i<6;i++){float k=float(i),R=.3+.235*k;vec2 b=abs(vec2(length(o)-R,p.z+.62))-vec2(.095,.62-.09*k);float d=length(max(b,0.))+min(max(b.x,b.y),0.)-.016;if(d<m.x)m=vec2(d,k+1.);}return m;}`,
  `vec3 skin(vec3 p,vec3 n,float id){return id<.5?vec3(.09,.17,.24):ramp((id-1.)/5.,vec3(1.,.68,.36),vec3(.95,.36,.26),vec3(.62,.16,.36),vec3(.16,.2,.42));}`,
  `vec3 back(vec2 v){return vec3(.09,.17,.24);}`,
  0.06,
)

export const scenes = Object.fromEntries(
  Object.entries({ orchid, dusk, tide, fern, coral, smoke, honey, halo, flare, ember, lagoon, moss, slate, bloom, orbs, loops, blocks, arches }).map(
    ([id, body]) => [id, { code: head + grain + body + tail }],
  ),
)
