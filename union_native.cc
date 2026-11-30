#include "manifold/manifold.h"
#include <cmath>
#include <cstdint>
#include <cstdio>
#include <exception>
#include <vector>

extern "C" int volume_union(const double *vertices,const uint64_t *indices,
    const size_t *vertex_offsets,const size_t *index_offsets,size_t count,
    double *volume,char *error,size_t error_size) {
  try {
    std::vector<manifold::Manifold> solids;
    solids.reserve(count);
    for(size_t i=0;i<count;++i) {
      manifold::MeshGL64 mesh;
      mesh.numProp=3;
      mesh.vertProperties.assign(vertices+vertex_offsets[i],vertices+vertex_offsets[i+1]);
      mesh.triVerts.assign(indices+index_offsets[i],indices+index_offsets[i+1]);
      manifold::Manifold solid(mesh);
      if(solid.Status()!=manifold::Manifold::Error::NoError) {
        std::snprintf(error,error_size,"input %zu rejected, status %d",i+1,int(solid.Status()));
        return 1;
      }
      if(!(solid.Volume()>0)) {
        std::snprintf(error,error_size,"input %zu is not a positive volume solid",i+1);
        return 1;
      }
      solids.push_back(std::move(solid));
    }
    auto result=manifold::Manifold::BatchBoolean(solids,manifold::OpType::Add);
    if(result.Status()!=manifold::Manifold::Error::NoError) {
      std::snprintf(error,error_size,"result rejected, status %d",int(result.Status()));
      return 1;
    }
    *volume=result.Volume();
    if(!std::isfinite(*volume)||!(*volume>0)) {
      std::snprintf(error,error_size,"result has zero or non-finite volume");
      return 1;
    }
    return 0;
  } catch(const std::exception &e) {
    std::snprintf(error,error_size,"%s",e.what());return 1;
  } catch(...) {
    std::snprintf(error,error_size,"unknown native exception");return 1;
  }
}
